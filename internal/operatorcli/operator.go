// Package operatorcli implements sourcelabctl local maintenance and scoped API tasks.
//
//	sourcelabctl passwd <username>
//	sourcelabctl metadata <https-origin> <repository-id>
//
// The passwd command reads a replacement password twice from the terminal
// without echo, hashes it with the same Argon2id parameters as registration,
// and updates the account in place. Passwords are never accepted as command
// arguments or environment variables.
package operatorcli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"golang.org/x/term"
)

var errUsage = errors.New("usage")

func usage() string {
	return fmt.Sprintf(`Usage:
  sourcelabctl passwd <username>
  sourcelabctl metadata <https-origin> <repository-id>

Reset a SourceLab account password. The identifier is matched
case-insensitively against usernames and email addresses. The new password is
read twice from an interactive terminal without echo; it is never accepted as
an argument or environment variable. Existing sessions for the account are
invalidated.

Uses the selected instance TOML and environment overrides for the database
and the minimum local password length. Default database URL: %s.

Read one repository’s metadata over HTTPS with a repository metadata token.
Supply the token via stdin or enter it without echo at the terminal prompt.
`, store.DefaultDatabaseURL)
}

// Run presents the operator command on the caller's streams and returns its exit status.
func Run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) int {
	if err := run(ctx, args, stdin, stdout, stderr); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, usage())
			return 2
		}
		fmt.Fprintf(stderr, "sourcelabctl: %v\n", err)
		return 1
	}
	return 0
}

func run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage())
		return nil
	case "passwd":
		return cmdPasswd(ctx, args[1:], stdin, stdout, stderr)
	case "metadata":
		return cmdMetadata(ctx, args[1:], stdin, stdout, stderr)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
}

func cmdPasswd(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) error {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, usage())
		return nil
	}
	if len(args) != 1 {
		return fmt.Errorf("%w: passwd requires exactly one username or email", errUsage)
	}
	identifier := strings.TrimSpace(args[0])
	if identifier == "" || strings.HasPrefix(identifier, "-") {
		return fmt.Errorf("%w: invalid account identifier %q", errUsage, args[0])
	}
	if !term.IsTerminal(int(stdin.Fd())) {
		return errors.New("standard input is not a terminal; run sourcelabctl from an interactive terminal (for Docker, use docker exec -it)")
	}

	password, err := readPassword("New password: ", stdin, stderr)
	if err != nil {
		return err
	}
	if password == "" {
		return errors.New("password must not be empty")
	}
	confirmation, err := readPassword("Retype new password: ", stdin, stderr)
	if err != nil {
		return err
	}
	if password != confirmation {
		return errors.New("passwords do not match")
	}

	manager, err := instanceconfig.Open(instanceconfig.PathFromEnv(), instanceconfig.Options{ReadOnly: true, Validate: instanceconfig.ValidateRuntime})
	if err != nil {
		return fmt.Errorf("instance configuration: %w", err)
	}
	db, err := openDatabase(ctx, manager)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	target, err := authapi.ResetPassword(ctx, db, identifier, password, manager)
	switch {
	case errors.Is(err, authapi.ErrPasswordResetUserNotFound):
		return fmt.Errorf("no account matched %q", identifier)
	case errors.Is(err, authapi.ErrPasswordResetAmbiguous):
		return fmt.Errorf("identifier %q matches more than one account", identifier)
	case errors.Is(err, authapi.ErrPasswordResetEmptyPassword):
		return errors.New("password must not be empty")
	case err != nil:
		return fmt.Errorf("reset password: %w", err)
	}

	fmt.Fprintf(stdout, "Password updated for %s.\n", target.Username)
	return nil
}

func openDatabase(ctx context.Context, manager *instanceconfig.Manager) (*sql.DB, error) {
	url := manager.Value("database.url").(string)
	// Opening SQLite with mode=rwc would silently create an empty database at
	// a mistyped path. Refuse a missing file instead.
	if dialect, path, err := store.DatabaseLocation(url); err == nil &&
		dialect == store.DialectSQLite && path != "" {
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			return nil, errors.New("configured SQLite database does not exist; check database.url or SOURCELAB_DATABASE_URL")
		}
	}
	db, err := store.Open(ctx, url)
	if err != nil {
		return nil, store.RedactDatabaseError(url, err)
	}
	return db, nil
}

func readPassword(prompt string, stdin *os.File, stderr io.Writer) (string, error) {
	fmt.Fprint(stderr, prompt)
	value, err := term.ReadPassword(int(stdin.Fd()))
	// ReadPassword suppresses the terminal echo, so the newline must be
	// written explicitly to keep subsequent prompts readable.
	fmt.Fprintln(stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(value), nil
}
