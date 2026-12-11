package main

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const userUsage = `usage:
  ovp-hub user [flags] reset-password <name>   set a one-time temporary password
  ovp-hub user [flags] disable-totp <name>     turn two-step verification off`

// errUserUsage marks a wrong invocation (exit code 2).
var errUserUsage = errors.New(userUsage)

// cmdUser implements `ovp-hub user`. Like backup it may run while the hub
// is serving.
func cmdUser(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	// store.Open would create a missing database; the command must not.
	if _, err := os.Stat(cfg.DBPath()); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stderr, "ovp-hub user: no database at %s\n", cfg.DBPath())
		return 1
	} else if err != nil {
		fmt.Fprintf(stderr, "ovp-hub user: %v\n", err)
		return 1
	}
	clk := clock.Real()
	st, err := store.Open(ctx, cfg.DBPath(), clk)
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub user: %v\n", err)
		return 1
	}
	defer st.Close()
	if err := runUser(ctx, rest, st, clk, stdout); err != nil {
		if errors.Is(err, errUserUsage) {
			fmt.Fprintln(stderr, err)
			return 2
		}
		fmt.Fprintf(stderr, "ovp-hub user: %v\n", err)
		return 1
	}
	return 0
}

// runUser implements the "user" subcommands. args are the words after
// "user". It works on the database directly, so it also helps when nobody
// can sign in any more; the master key is not needed.
func runUser(ctx context.Context, args []string, st *store.Store, clk clock.Clock, out io.Writer) error {
	if len(args) != 2 || args[1] == "" {
		return errUserUsage
	}
	action, name := args[0], args[1]
	if action != "reset-password" && action != "disable-totp" {
		return errUserUsage
	}
	u, err := st.UserByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("user %q not found", name)
	}
	if err != nil {
		return err
	}
	svc := auth.NewService(st, nil, clk) // neither command touches sealed data

	// Both commands rescue a user who cannot sign in, so they also lift the
	// user's sign-in lockout, in the serving hub too (auth.ClearLockout). It
	// runs first: if it fails, nothing has changed yet.
	switch action {
	case "reset-password":
		temp, err := tempPassword()
		if err != nil {
			return err
		}
		if err := svc.ClearLockout(ctx, u.Username); err != nil {
			return err
		}
		if err := svc.SetPassword(ctx, u.ID, temp, true); err != nil {
			return err
		}
		if err := cliAudit(ctx, st, clk, "user.reset_password", u); err != nil {
			return err
		}
		fmt.Fprintf(out, "Temporary password for %q: %s\n", u.Username, temp)
		fmt.Fprintln(out, "It is shown only once. All sessions of this user were ended, any sign-in lockout was lifted, and a new password must be chosen at the next sign-in.")
		if u.Disabled {
			fmt.Fprintln(out, "Note: this account is disabled; an administrator has to enable it before it can sign in.")
		}
	case "disable-totp":
		if u.TOTPSecretEnc == nil {
			fmt.Fprintf(out, "Two-step verification was not enabled for %q; nothing changed.\n", u.Username)
			return nil
		}
		if err := svc.ClearLockout(ctx, u.Username); err != nil {
			return err
		}
		if err := svc.DisableTOTP(ctx, u.ID); err != nil {
			return err
		}
		if err := cliAudit(ctx, st, clk, "user.disable_totp", u); err != nil {
			return err
		}
		fmt.Fprintf(out, "Two-step verification is now off for %q, and any sign-in lockout was lifted.\n", u.Username)
	}
	return nil
}

// tempPassword returns 20 random lower-case base32 characters in four
// groups (100 bits), e.g. "k3v9a-mq2xw-7hd4n-zb6tc".
func tempPassword() (string, error) {
	raw := make([]byte, 13)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw))[:20]
	return s[0:5] + "-" + s[5:10] + "-" + s[10:15] + "-" + s[15:20], nil
}

func cliAudit(ctx context.Context, st *store.Store, clk clock.Clock, action string, u *store.User) error {
	detail, _ := json.Marshal(map[string]string{"username": u.Username, "via": "command line"})
	return st.AppendAudit(ctx, store.AuditEntry{
		At:       clk.Now().UnixMilli(),
		Username: "cli",
		IP:       "",
		Action:   action,
		Target:   "user:" + strconv.FormatInt(u.ID, 10),
		Detail:   string(detail),
	})
}
