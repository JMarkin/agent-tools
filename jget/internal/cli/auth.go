package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/auth"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/session"
)

// loginCmd fills a login form with the credentials of a session.
func (a *app) loginCmd() *cobra.Command {
	var otpEnv string
	cmd := &cobra.Command{
		Use:               "login <url>",
		Short:             "Log in through a form and store the cookies in a session",
		Args:              exactlyOne("login"),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(cmd *cobra.Command, args []string) error {
			return a.doLogin(cmd.Context(), args[0], otpEnv)
		}),
	}
	cmd.Flags().StringVar(&otpEnv, "otp-secret-env", "", "environment variable holding the TOTP secret")
	return cmd
}

// doLogin discovers the form, submits it and stores the resulting cookies.
func (a *app) doLogin(ctx context.Context, pageURL, otpEnv string) error {
	name := a.cfg.Session
	if name == "" {
		return errs.New(errs.Usage, "login needs --session <name>")
	}
	if err := session.Validate(name); err != nil {
		return err
	}
	creds, err := loginCredentials(name, otpEnv)
	if err != nil {
		return err
	}
	c, err := a.httpClient()
	if err != nil {
		return err
	}
	cookies, err := auth.Login(ctx, c, pageURL, creds)
	if err != nil {
		return err
	}
	if len(cookies) == 0 {
		return errs.New(errs.Failure, "the site set no cookies, so session %q would stay empty", name).
			WithHint("check that the login page is the one that issues the session")
	}
	if err := a.sessionStore().Save(name, storedCookies(cookies)); err != nil {
		return err
	}
	return a.writeString(fmt.Sprintf("stored %d cookies in session %s\n", len(cookies), name))
}

// loginCredentials reads the secrets of one session from the environment. The
// values never reach a stream, an error message or a log line.
func loginCredentials(name, otpEnv string) (auth.Credentials, error) {
	prefix := "JGET_LOGIN_" + strings.ToUpper(name)
	user := os.Getenv(prefix + "_USER")
	password := os.Getenv(prefix + "_PASSWORD")
	if user == "" || password == "" {
		return auth.Credentials{}, errs.New(errs.Usage, "no credentials for session %q", name).
			WithHint("export %s_USER and %s_PASSWORD", prefix, prefix)
	}
	creds := auth.Credentials{User: user, Password: password}
	if otpEnv == "" {
		return creds, nil
	}
	secret := os.Getenv(otpEnv)
	if secret == "" {
		return auth.Credentials{}, errs.New(errs.Usage, "--otp-secret-env %s is empty or unset", otpEnv)
	}
	code, err := auth.TOTP(secret, time.Now())
	if err != nil {
		return auth.Credentials{}, err
	}
	creds.OTP = code
	return creds, nil
}

// otpCmd prints one one-time code.
func (a *app) otpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "otp <name>",
		Short: "Print a TOTP code from JGET_OTP_<NAME>_SECRET",
		Args:  exactlyOne("otp"),
		// A secret name is never a path.
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			return a.printOTP(args[0])
		}),
	}
}

// printOTP writes the code alone, one line, no padding.
func (a *app) printOTP(name string) error {
	key := "JGET_OTP_" + strings.ToUpper(name) + "_SECRET"
	secret := os.Getenv(key)
	if secret == "" {
		return errs.New(errs.Usage, "no TOTP secret in %s", key).
			WithHint("export %s", key)
	}
	code, err := auth.TOTP(secret, time.Now())
	if err != nil {
		return err
	}
	return a.writeString(code + "\n")
}

// storedCookies converts response cookies into the on-disk shape.
func storedCookies(cookies []*http.Cookie) []session.StoredCookie {
	out := make([]session.StoredCookie, 0, len(cookies))
	for _, c := range cookies {
		out = append(out, session.StoredCookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HTTPOnly: c.HttpOnly,
			Expires:  expiresAt(c),
		})
	}
	return out
}

// expiresAt returns the expiry of a cookie, or nil for a session cookie.
func expiresAt(c *http.Cookie) *time.Time {
	if c.Expires.IsZero() {
		return nil
	}
	at := c.Expires.UTC()
	return &at
}
