package auth

import (
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// totpPeriod is the 30 second window the contract pins.
const totpPeriod = 30

// totpOptions are the parameters every mainstream authenticator uses.
var totpOptions = totp.ValidateOpts{
	Period:    totpPeriod,
	Digits:    otp.DigitsSix,
	Algorithm: otp.AlgorithmSHA1,
}

// TOTP returns the six-digit code of secret at instant at.
func TOTP(secret string, at time.Time) (string, error) {
	code, err := totp.GenerateCodeCustom(normalizeSecret(secret), at, totpOptions)
	if err != nil {
		return "", errs.Wrap(errs.Usage, err, "bad TOTP secret").
			WithHint("use the base32 secret the site shows, spaces and lowercase are fine")
	}
	return code, nil
}

// normalizeSecret drops the spaces sites add to grouped secrets.
func normalizeSecret(secret string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
}
