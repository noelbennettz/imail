package setup

import (
	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/services/auth"
	"github.com/noelbennettz/imail/signal"
	"github.com/noelbennettz/imail/utils/errors"
)

// Finish marks initialization as complete
func Finish() error {
	cfg, err := config.ReadConfig()
	if err != nil {
		return errors.Wrap(err)
	}
	cfg.IsInit = true

	// Generate the DKIM key here too: the DNS step creates it during the
	// normal wizard flow, so finishing through the API without viewing that
	// step must not leave the first restart without a signing key.
	auth.DkimGen()

	err = config.WriteConfig(cfg)
	if err != nil {
		return errors.Wrap(err)
	}
	// The setup token has done its job: drop it from memory and close the setup
	// API for good.
	ClearToken()
	// Initialization complete
	signal.InitChan <- true
	return nil
}
