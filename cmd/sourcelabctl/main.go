// Command sourcelabctl performs operator-only SourceLab maintenance tasks
// against the configured database.
//
//	sourcelabctl passwd <username>
//
// The passwd command reads a replacement password twice from the terminal
// without echo, hashes it with the same Argon2id parameters as registration,
// and updates the account in place. Passwords are never accepted as command
// arguments or environment variables.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"golang.org/x/term"
)

var errUsage = errors.New("usage")

func usage() string {
	return fmt.Sprintf(`Usage:
  sourcelabctl passwd <username>

Reset a SourceLab account password. The identifier is matched
case-insensitively against usernames and email addresses. The new password is
read twice from an interactive terminal without echo; it is never accepted as
an argument or environment variable. Existing sessions for the account are
invalidated.

The database is selected by SOURCELAB_DATABASE_URL (default %s).
`, store.DefaultDatabaseURL)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, usage())
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "sourcelabctl: %v\n", err)
		os.Exit(1)
	}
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

	db, err := openDatabase(ctx)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	target, err := authapi.ResetPassword(ctx, db, identifier, password)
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

func databaseURL() string {
	if value := os.Getenv("SOURCELAB_DATABASE_URL"); value != "" {
		return value
	}
	return store.DefaultDatabaseURL
}

func openDatabase(ctx context.Context) (*sql.DB, error) {
	url := databaseURL()
	// Opening SQLite with mode=rwc would silently create an empty database at
	// a mistyped path. Refuse a missing file instead so a typo cannot look like
	// a successful connection followed by a confusing schema error.
	if dialect, path, err := store.DatabaseLocation(url); err == nil &&
		dialect == store.DialectSQLite && path != "" {
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			return nil, fmt.Errorf("SQLite database %q does not exist; check SOURCELAB_DATABASE_URL", path)
		}
	}
	return store.Open(ctx, url)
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
