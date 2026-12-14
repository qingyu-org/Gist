package db

import (
	"crypto/md5"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MigrationVersion struct {
	ID      uint `gorm:"primaryKey"`
	Version uint
}

func applyMigrations(dbInfo *databaseInfo) error {
	switch dbInfo.Type {
	case SQLite, PostgreSQL, MySQL:
		return applyAllMigrations(dbInfo.Type)
	default:
		return fmt.Errorf("unknown database type: %s", dbInfo.Type)
	}
}
func applyAllMigrations(dbType databaseType) error {
	if err := db.AutoMigrate(&MigrationVersion{}); err != nil {
		log.Fatal().Err(err).Msg("Error creating migration version table")
		return err
	}

	var currentVersion MigrationVersion
	db.First(&currentVersion)
	migrations := []struct {
		Version uint
		DBTypes []databaseType // nil = all types
		Func    func(*gorm.DB) error
	}{
		{1, []databaseType{SQLite}, v1_modifyConstraintToSSHKeys},
		{2, []databaseType{SQLite}, v2_lowercaseEmails},
		{3, nil, v3_normalizedColumns},
		{4, nil, v4_uniqueUsername},
		{5, nil, v5_gistCommentsCount},
		{6, nil, v6_gistCommentParents},
		{7, nil, v7_avatarHashes},
		{8, nil, v8_backfillActivity},
		{9, nil, v9_backfillTOTPStep},
		{10, nil, v10_backfillRecoveryCodesVersion},
	}

	for _, m := range migrations {
		if m.Version <= currentVersion.Version {
			continue
		}
		// Skip migrations not intended for this DB type
		if len(m.DBTypes) > 0 {
			applicable := false
			for _, t := range m.DBTypes {
				if t == dbType {
					applicable = true
					break
				}
			}
			if !applicable {
				// Advance version so we don't retry on next startup
				currentVersion.Version = m.Version
				if err := db.Save(&currentVersion).Error; err != nil {
					log.Error().Err(err).Msg(fmt.Sprintf("Error saving migration %d version:", m.Version))
					return err
				}
				continue
			}
		}

		tx := db.Begin()
		if err := tx.Error; err != nil {
			log.Fatal().Err(err).Msg("Error starting transaction")
			return err
		}
		if err := m.Func(tx); err != nil {
			tx.Rollback()
			log.Fatal().Err(err).Msg(fmt.Sprintf("Error applying migration %d:", m.Version))
			return err
		}

		// Record the version in the same transaction as the migration itself,
		// so a version that cannot be stored rolls the migration back instead
		// of leaving changed data behind a database that still looks older.
		// The error has to reach the caller: swallowing it made Setup report
		// success and every restart apply the migration again.
		currentVersion.Version = m.Version
		if err := tx.Save(&currentVersion).Error; err != nil {
			tx.Rollback()
			log.Error().Err(err).Msg(fmt.Sprintf("Error saving migration %d version:", m.Version))
			return err
		}

		if err := tx.Commit().Error; err != nil {
			log.Fatal().Err(err).Msg(fmt.Sprintf("Error committing migration %d:", m.Version))
			return err
		}

		log.Info().Msg(fmt.Sprintf("Migration %d applied successfully", m.Version))
	}

	return nil
}

// Modify the constraint on the ssh_keys table to use ON DELETE CASCADE
func v1_modifyConstraintToSSHKeys(tx *gorm.DB) error {
	createSQL := `
	CREATE TABLE ssh_keys_temp (
		id integer primary key,
		title text,
		content text,
		sha text,
		created_at integer,
		last_used_at integer,
		user_id integer
		constraint fk_users_ssh_keys references users(id) on update cascade on delete cascade
	);
	`

	if err := tx.Exec(createSQL).Error; err != nil {
		return err
	}
	// Copy data from the old table to the new table
	copySQL := `INSERT INTO ssh_keys_temp SELECT * FROM ssh_keys;`
	if err := tx.Exec(copySQL).Error; err != nil {
		return err
	}

	// Drop the old table
	dropSQL := `DROP TABLE ssh_keys;`
	if err := tx.Exec(dropSQL).Error; err != nil {
		return err
	}

	// Rename the new table to the original table name
	renameSQL := `ALTER TABLE ssh_keys_temp RENAME TO ssh_keys;`
	return tx.Exec(renameSQL).Error
}
func v2_lowercaseEmails(tx *gorm.DB) error {
	// Copy the lowercase emails into the new column
	copySQL := `UPDATE users SET email = lower(email);`
	return tx.Exec(copySQL).Error
}
func v3_normalizedColumns(tx *gorm.DB) error {
	if err := tx.Model(&User{}).Where("username_normalized = '' OR username_normalized IS NULL").
		Updates(map[string]interface{}{"username_normalized": gorm.Expr("LOWER(username)")}).Error; err != nil {
		return err
	}
	return tx.Model(&Gist{}).Where("url_normalized = '' OR url_normalized IS NULL").
		Updates(map[string]interface{}{"url_normalized": gorm.Expr("LOWER(url)")}).Error
}

// v4_uniqueUsername turns the plain index on users.username_normalized into a
// unique one. Usernames are compared case-insensitively everywhere (login,
// registration, profile URLs), so two accounts whose names differ only by case
// must not exist; until now that was only enforced in the registration handler,
// which two simultaneous sign-ups can slip past.
//
// Older databases cannot be repaired automatically, so duplicates win: the
// migration keeps the plain index and logs the offending names instead of
// refusing to start the server.
func v4_uniqueUsername(tx *gorm.DB) error {
	var duplicates []string
	if err := tx.Raw(`SELECT username_normalized FROM users
		GROUP BY username_normalized HAVING COUNT(*) > 1`).Scan(&duplicates).Error; err != nil {
		return err
	}
	if len(duplicates) > 0 {
		log.Warn().Strs("usernames", duplicates).
			Msg("Duplicate usernames exist; keeping the non-unique index. Rename the accounts listed to enable the unique index.")
		return nil
	}

	if tx.Migrator().HasIndex(&User{}, "idx_users_username_normalized") {
		if err := tx.Migrator().DropIndex(&User{}, "idx_users_username_normalized"); err != nil {
			return err
		}
	}
	return tx.Exec("CREATE UNIQUE INDEX idx_users_username_normalized ON users (username_normalized)").Error
}

// v5_gistCommentsCount sets the comments counter of the gists created before
// comments existed, which AutoMigrate added as NULL, so that it can be
// incremented.
func v5_gistCommentsCount(tx *gorm.DB) error {
	return tx.Model(&Gist{}).Where("nb_comments IS NULL").
		UpdateColumn("nb_comments", 0).Error
}

// v6_gistCommentParents marks the comments written before replies existed as
// top-level ones: AutoMigrate added their parent_id as NULL, which no query
// matches, so they disappeared from every page.
func v6_gistCommentParents(tx *gorm.DB) error {
	return tx.Model(&GistComment{}).Where("parent_id IS NULL").
		UpdateColumn("parent_id", 0).Error
}

// v7_avatarHashes moves accounts onto the Gravatar key of their email address,
// now that a picture is derived from the address instead of being copied from a
// provider CDN or an upload that the panel no longer offers.
func v7_avatarHashes(tx *gorm.DB) error {
	var users []User
	if err := tx.Select("id", "email", "md5_hash").Find(&users).Error; err != nil {
		return err
	}

	for _, user := range users {
		email := strings.ToLower(strings.TrimSpace(user.Email))
		if email == "" {
			// Older releases filled this with a random hash so that a
			// mailless account still got a Gravatar identicon; that picture
			// is no longer wanted — it must fall back to the default avatar.
			if user.MD5Hash != "" {
				if err := tx.Model(&User{}).Where("id = ?", user.ID).UpdateColumn("md5_hash", "").Error; err != nil {
					return err
				}
			}
			continue
		}

		hash := fmt.Sprintf("%x", md5.Sum([]byte(email)))
		if hash == user.MD5Hash {
			continue
		}

		if err := tx.Model(&User{}).Where("id = ?", user.ID).UpdateColumn("md5_hash", hash).Error; err != nil {
			return err
		}
	}

	// Whatever those columns still hold (provider URLs, uploaded file names) is
	// no longer rendered anywhere.
	return tx.Model(&User{}).Where("avatar_url <> ''").UpdateColumn("avatar_url", "").Error
}

// activityKey identifies one user's counter for one day.
type activityKey struct {
	userID uint
	day    string
}

// v8_backfillActivity records the gists created before the activity counters
// existed, so upgraded instances show their history in the contribution
// heatmaps. Existing counters win: the insert only creates the per-day rows
// that have none, because a stored count may include edits that the aggregate
// table cannot reconstruct. The migration version makes the scan run once, so
// later restarts neither rescan nor accumulate again.
func v8_backfillActivity(tx *gorm.DB) error {
	rows, err := tx.Model(&Gist{}).Select("user_id", "created_at").Rows()
	if err != nil {
		return err
	}

	counts := map[activityKey]int{}
	for rows.Next() {
		var userID uint
		var createdAt int64
		if err := rows.Scan(&userID, &createdAt); err != nil {
			rows.Close()
			return err
		}
		if userID == 0 {
			continue
		}
		counts[activityKey{userID, activityDay(time.Unix(createdAt, 0))}]++
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return rowsErr
	}

	missing := make([]Activity, 0, len(counts))
	for key, count := range counts {
		missing = append(missing, Activity{UserID: key.userID, Day: key.day, Count: count})
	}
	if len(missing) == 0 {
		return nil
	}

	// DoNothing leaves a counter that already exists untouched on every
	// supported database (SQLite and PostgreSQL keep the conflict, MySQL's
	// builder turns it into a no-op ON DUPLICATE KEY UPDATE).
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(missing, 500).Error; err != nil {
		return err
	}
	log.Info().Msgf("Recorded the activity of %d upgraded gist day(s)", len(missing))
	return nil
}

// v9_backfillTOTPStep gives TOTP rows created before replay protection a usable
// last_used_step. AutoMigrate adds the column as NULL on existing databases;
// without this backfill the conditional UPDATE that consumes a passcode step
// would never match those rows and existing accounts could not sign in. The
// UPDATE itself also handles NULL defensively, so rows written in the window
// between column creation and this migration cannot be locked out either.
func v9_backfillTOTPStep(tx *gorm.DB) error {
	return tx.Model(&TOTP{}).Where("last_used_step IS NULL").UpdateColumn("last_used_step", 0).Error
}

// v10_backfillRecoveryCodesVersion gives TOTP rows created before the atomic
// recovery-code compare-and-swap a version of 0. AutoMigrate adds the column
// as NULL on existing databases; the compare-and-swap also uses COALESCE so a
// row still carrying NULL behaves as version 0.
func v10_backfillRecoveryCodesVersion(tx *gorm.DB) error {
	return tx.Model(&TOTP{}).Where("recovery_codes_version IS NULL").UpdateColumn("recovery_codes_version", 0).Error
}
