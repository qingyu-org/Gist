package actions

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qingyu-org/Gist/internal/config"
	"github.com/qingyu-org/Gist/internal/db"
	"github.com/qingyu-org/Gist/internal/settings"
	"github.com/rs/zerolog/log"
)

// pruneRecords deletes records that passed their retention period. Each kind
// is governed by its own setting; a value of 0 keeps that kind forever.
// Deletion happens in bounded batches (see db.deleteInBatches) so a large
// backlog is trimmed incrementally instead of in one long transaction.
func pruneRecords() {
	now := time.Now()
	var summary []string

	if d := settings.RetentionNotifications(); d > 0 {
		notifications, reads, err := db.PruneNotifications(now.Add(-d).Unix())
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune notifications")
		} else if notifications > 0 || reads > 0 {
			summary = append(summary, fmt.Sprintf("notifications=%d notification_reads=%d", notifications, reads))
		}
	}

	if d := settings.RetentionModeration(); d > 0 {
		n, err := db.PruneModerationReviews(now.Add(-d).Unix())
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune moderation reviews")
		} else if n > 0 {
			summary = append(summary, fmt.Sprintf("moderation_reviews=%d", n))
		}
	}

	if d := settings.RetentionAuditLogs(); d > 0 {
		n, err := db.PruneAuditLogs(now.Add(-d).Unix())
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune audit logs")
		} else if n > 0 {
			summary = append(summary, fmt.Sprintf("audit_logs=%d", n))
		}
	}

	if d := settings.RetentionInvitations(); d > 0 {
		n, err := db.PruneInvitations(now.Add(-d).Unix())
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune invitations")
		} else if n > 0 {
			summary = append(summary, fmt.Sprintf("invitations=%d", n))
		}
	}

	if d := settings.RetentionActivity(); d > 0 {
		cutoffDay := now.Add(-d).Format("2006-01-02")
		n, err := db.PruneActivityBefore(cutoffDay)
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune activity")
		} else if n > 0 {
			summary = append(summary, fmt.Sprintf("activity=%d", n))
		}
	}

	if d := settings.RetentionSessions(); d > 0 {
		n, err := pruneSessionFiles(filepath.Join(config.GetHomeDir(), "sessions"), now.Add(-d))
		if err != nil {
			log.Error().Err(err).Msg("Cannot prune session files")
		} else if n > 0 {
			summary = append(summary, fmt.Sprintf("session_files=%d", n))
		}
	}

	if len(summary) > 0 {
		log.Info().Str("pruned", strings.Join(summary, " ")).Msg("Pruned expired records")
	}
}

// pruneSessionFiles removes stale gorilla/sessions files from the session
// directory. Only regular files named with the store's "session_" prefix are
// considered; the encryption key and any other file are left alone. The
// default retention is longer than the one-year session cookie, so an active
// session is never removed while its cookie could still be presented.
func pruneSessionFiles(dir string, before time.Time) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}

	removed := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "session_") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if !info.ModTime().Before(before) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			log.Warn().Err(err).Msgf("Cannot remove stale session file %s", name)
			continue
		}
		removed++
	}
	return removed, nil
}
