package cron_server

import (
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/services/del_email"
	log "github.com/sirupsen/logrus"
)

// trashCleanupLoop removes trashed messages once they are older than the
// configured retention. It runs once a day; a value of 0 disables it, which is
// the default because emptying Trash by hand is predictable.
func trashCleanupLoop() {
	for {
		runTrashCleanup(time.Now())
		time.Sleep(24 * time.Hour)
	}
}

// runTrashCleanup performs one pass. It is separated from the loop so the
// behaviour can be tested without waiting a day.
func runTrashCleanup(now time.Time) {
	if config.Instance == nil || !config.IsInit {
		return
	}
	days := config.Instance.TrashRetentionDays
	if days <= 0 {
		return
	}
	count, err := del_email.PurgeTrashBefore(now.AddDate(0, 0, -days))
	if err != nil {
		log.Errorf("Trash retention failed: %+v", err)
		return
	}
	if count > 0 {
		log.Infof("Trash retention removed %d message copies older than %d days", count, days)
	}
}
