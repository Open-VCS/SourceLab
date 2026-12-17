package operatorcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/repometadata"
	"golang.org/x/term"
)

func metadataOrigin(raw string) (string, error) {
	origin, err := repometadata.ParseOrigin(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errUsage, err)
	}
	return origin, nil
}

func cmdMetadata(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) error {
	if len(args) != 2 || !repometadata.IsID(args[1]) {
		return fmt.Errorf("%w: metadata requires the HTTPS origin and exact repository UUID", errUsage)
	}
	origin, err := metadataOrigin(args[0])
	if err != nil {
		return err
	}
	var token string
	if term.IsTerminal(int(stdin.Fd())) {
		token, err = readPassword("Repository metadata token: ", stdin, stderr)
	} else {
		limited, readErr := io.ReadAll(io.LimitReader(stdin, 257))
		if readErr != nil || len(limited) > 256 {
			return errors.New("could not read a bounded metadata token from stdin")
		}
		token = strings.TrimSpace(string(limited))
	}
	if err != nil {
		return errors.New("could not read the metadata token from the terminal")
	}
	if _, ok := repometadata.Parse(token); !ok {
		return errors.New("expected a repository metadata token")
	}
	m, err := repometadata.Fetch(ctx, repometadata.NewHTTPClient(), origin, args[1], token)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(m)
}
