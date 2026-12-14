package totp

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"html/template"
	"image/png"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"
)

const (
	secretSize = 16
	// totpPeriod is the standard 30-second time step shared with every
	// authenticator app.
	totpPeriod = 30
)

func GenerateQRCode(username, siteUrl string, secret []byte) (string, template.URL, []byte, error) {
	var err error
	if secret == nil {
		secret, err = generateSecret()
		if err != nil {
			return "", "", nil, err
		}
	}

	otpKey, err := totp.Generate(totp.GenerateOpts{
		SecretSize:  secretSize,
		Issuer:      "QingyuGist (" + strings.ReplaceAll(siteUrl, ":", "") + ")",
		AccountName: username,
		Secret:      secret,
	})
	if err != nil {
		return "", "", nil, err
	}

	qrcode, err := otpKey.Image(320, 240)
	if err != nil {
		return "", "", nil, err
	}

	var imgBytes bytes.Buffer
	if err = png.Encode(&imgBytes, qrcode); err != nil {
		return "", "", nil, err
	}

	qrcodeImage := template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(imgBytes.Bytes()))

	return otpKey.Secret(), qrcodeImage, secret, nil
}

func Validate(passcode, secret string) bool {
	return totp.Validate(passcode, secret)
}

// ValidateStep checks a TOTP passcode and returns the 30-second time step that
// produced it. The current step and its immediate neighbours are accepted so a
// slightly skewed clock still works; callers persist the returned step and
// reject any passcode that maps to a step already used, which closes the replay
// window of a captured code.
func ValidateStep(passcode, secret string, now time.Time) (int64, bool) {
	code := strings.TrimSpace(passcode)
	if len(code) != 6 {
		return 0, false
	}

	step := now.Unix() / totpPeriod
	for _, candidate := range []int64{step - 1, step, step + 1} {
		if candidate < 0 {
			continue
		}
		expected, err := hotp.GenerateCodeCustom(secret, uint64(candidate), hotp.ValidateOpts{
			Digits:    otp.DigitsSix,
			Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}

func generateSecret() ([]byte, error) {
	secret := make([]byte, secretSize)
	_, err := rand.Reader.Read(secret)
	if err != nil {
		return nil, err
	}

	return secret, nil
}
