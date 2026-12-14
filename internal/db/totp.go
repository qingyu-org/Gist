package db

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/qingyu-org/Gist/internal/auth/password"
	ogtotp "github.com/qingyu-org/Gist/internal/auth/totp"
	"github.com/qingyu-org/Gist/internal/config"
	"gorm.io/gorm"
)

type TOTP struct {
	ID            uint `gorm:"primaryKey"`
	UserID        uint `gorm:"uniqueIndex"`
	User          User `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	Secret        string
	RecoveryCodes jsonData `gorm:"type:json"`
	// RecoveryCodesVersion is incremented on every recovery code change. It is
	// the compare-and-swap version used when consuming a code, so concurrent
	// requests cannot reuse the same code or restore previously consumed ones.
	RecoveryCodesVersion int64
	CreatedAt            int64
	LastUsedAt           int64
	// LastUsedStep is the 30-second time step of the most recent passcode that
	// was accepted. Passcodes from the same or an earlier step are rejected, so
	// a captured code cannot be replayed within its validity window.
	LastUsedStep int64
}

func GetTOTPByUserID(userID uint) (*TOTP, error) {
	var totp TOTP
	err := db.Where("user_id = ?", userID).First(&totp).Error
	return &totp, err
}

func (totp *TOTP) StoreSecret(secret string) error {
	secretBytes := []byte(secret)
	encrypted, err := ogtotp.AESEncrypt(config.SecretKey, secretBytes)
	if err != nil {
		return err
	}

	totp.Secret = base64.URLEncoding.EncodeToString(encrypted)
	return nil
}

func (totp *TOTP) decryptSecret() (string, error) {
	ciphertext, err := base64.URLEncoding.DecodeString(totp.Secret)
	if err != nil {
		return "", err
	}
	secretBytes, err := ogtotp.AESDecrypt(config.SecretKey, ciphertext)
	if err != nil {
		return "", err
	}
	return string(secretBytes), nil
}

// ValidateCodeStep verifies a TOTP passcode against the server clock and
// returns the time step that produced it. Callers must still call ConsumeStep
// before treating the passcode as accepted, so the same step cannot be used
// twice.
func (totp *TOTP) ValidateCodeStep(code string) (int64, bool, error) {
	secret, err := totp.decryptSecret()
	if err != nil {
		return 0, false, err
	}
	step, ok := ogtotp.ValidateStep(code, secret, time.Now())
	return step, ok, nil
}

// ConsumeStep records step as used. It reports false when the step (or a
// newer one) was already consumed, rejecting replays. The conditional UPDATE
// makes the check atomic across concurrent login requests. COALESCE treats a
// legacy row whose last_used_step is still NULL as never used, so an upgrade
// cannot lock an existing TOTP account out.
func (totp *TOTP) ConsumeStep(step int64) (bool, error) {
	res := db.Model(&TOTP{}).
		Where("id = ? AND COALESCE(last_used_step, 0) < ?", totp.ID, step).
		Update("last_used_step", step)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	totp.LastUsedStep = step
	return true, nil
}

func (totp *TOTP) ValidateRecoveryCode(code string) (bool, error) {
	// Validate against the current row and remove the matched code with a
	// compare-and-swap on RecoveryCodesVersion. A stale snapshot can neither
	// accept the same code twice across concurrent requests nor write earlier
	// consumed codes back when two different codes are consumed concurrently.
	for attempt := 0; attempt < 16; attempt++ {
		var current TOTP
		if err := db.Where("id = ?", totp.ID).First(&current).Error; err != nil {
			return false, err
		}
		// An account can have TOTP without recovery codes (for example one
		// created before codes were generated). That is "no match", not an
		// internal error.
		if len(current.RecoveryCodes) == 0 {
			return false, nil
		}

		var hashedCodes []string
		if err := json.Unmarshal(current.RecoveryCodes, &hashedCodes); err != nil {
			return false, err
		}

		matched := -1
		for i, hashedCode := range hashedCodes {
			ok, err := password.VerifyPassword(code, hashedCode)
			if err != nil {
				return false, err
			}
			if ok {
				matched = i
				break
			}
		}
		if matched == -1 {
			return false, nil
		}

		remaining, err := json.Marshal(slices.Delete(hashedCodes, matched, matched+1))
		if err != nil {
			return false, err
		}
		res := db.Model(&TOTP{}).
			Where("id = ? AND COALESCE(recovery_codes_version, 0) = ?", totp.ID, current.RecoveryCodesVersion).
			Updates(map[string]interface{}{
				"recovery_codes":         jsonData(remaining),
				"recovery_codes_version": current.RecoveryCodesVersion + 1,
			})
		if res.Error != nil {
			return false, res.Error
		}
		if res.RowsAffected == 1 {
			totp.RecoveryCodes = remaining
			totp.RecoveryCodesVersion = current.RecoveryCodesVersion + 1
			return true, nil
		}
		// Another request changed the codes between our read and write.
		// Reload and verify again against the fresh row.
	}
	return false, nil
}
func (totp *TOTP) GenerateRecoveryCodes() ([]string, error) {
	codes, plainCodes, err := generateRandomCodes()
	if err != nil {
		return nil, err
	}

	codesJson, err := json.Marshal(codes)
	if err != nil {
		return nil, err
	}
	res := db.Model(&TOTP{}).
		Where("id = ?", totp.ID).
		Updates(map[string]interface{}{
			"recovery_codes":         jsonData(codesJson),
			"recovery_codes_version": gorm.Expr("COALESCE(recovery_codes_version, 0) + 1"),
		})
	if res.Error != nil {
		return nil, res.Error
	}
	totp.RecoveryCodes = codesJson
	totp.RecoveryCodesVersion++
	return plainCodes, nil
}
func (totp *TOTP) Create() error {
	return db.Create(&totp).Error
}

func (totp *TOTP) Delete() error {
	return db.Delete(&totp).Error
}

func generateRandomCodes() ([]string, []string, error) {
	const count = 5
	const length = 10
	codes := make([]string, count)
	plainCodes := make([]string, count)
	for i := 0; i < count; i++ {
		bytes := make([]byte, (length+1)/2)
		if _, err := rand.Read(bytes); err != nil {
			return nil, nil, err
		}
		hexCode := hex.EncodeToString(bytes)
		code := fmt.Sprintf("%s-%s", hexCode[:length/2], hexCode[length/2:])
		plainCodes[i] = code
		hashed, err := password.HashPassword(code)
		if err != nil {
			return nil, nil, err
		}
		codes[i] = hashed
	}
	return codes, plainCodes, nil
}

// -- DTO -- //

type TOTPDTO struct {
	Code string `form:"code" validate:"max=50"`
}
