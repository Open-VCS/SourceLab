package store

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

// RedactDatabaseError suppresses the full DSN and authentication material in
// driver errors without discarding the actual cause (for example, a timeout,
// syntax error or access denial). The input connection string is never logged.
func RedactDatabaseError(databaseURL string, err error) error {
	if err == nil || databaseURL == "" {
		return err
	}
	values := []string{databaseURL}
	if _, dsn, _, normalizeErr := normalizeDatabaseURL(databaseURL); normalizeErr == nil && dsn != "" {
		values = append(values, dsn)
	}
	if u, parseErr := url.Parse(databaseURL); parseErr == nil {
		if u.User != nil {
			values = append(values, u.User.String())
			if password, present := u.User.Password(); present && password != "" {
				values = append(values, password, url.QueryEscape(password), url.PathEscape(password))
			}
		}
		for key, valuesForKey := range u.Query() {
			key := strings.ToLower(key)
			switch {
			case strings.Contains(key, "pass"), strings.Contains(key, "secret"), strings.Contains(key, "token"):
				for _, value := range valuesForKey {
					values = append(values, value, url.QueryEscape(value), url.PathEscape(value))
				}
			}
		}
	}
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	message := err.Error()
	redacted := message
	for _, v := range values {
		if v != "" {
			redacted = strings.ReplaceAll(redacted, v, "[redacted]")
		}
	}
	if redacted == message {
		return err
	}
	return errors.New(redacted)
}
