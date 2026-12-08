package repoapi

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var topicPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func repositoryWebsite(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	const maxWebsiteBytes = 2048
	invalid := errors.New("website must be an absolute HTTP or HTTPS URL without credentials (at most 2048 bytes)")
	u, err := url.Parse(value)
	if err != nil || len(value) > maxWebsiteBytes || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" || u.User != nil || strings.ContainsRune(value, '\\') {
		return "", invalid
	}
	canonical := u.String()
	if len(canonical) > maxWebsiteBytes {
		return "", invalid
	}
	return canonical, nil
}

func repositoryTopics(supplied []string) (string, error) {
	if len(supplied) > 20 {
		return "", errors.New("provide at most 20 repository topics")
	}
	seen := make(map[string]bool, len(supplied))
	topics := make([]string, 0, len(supplied))
	for _, raw := range supplied {
		value := strings.ToLower(strings.TrimSpace(raw))
		if len(value) > 30 || !topicPattern.MatchString(value) {
			return "", errors.New("topics must have 1 to 30 letters, digits, or single hyphens between words")
		}
		if !seen[value] {
			topics = append(topics, value)
			seen[value] = true
		}
	}
	data, err := json.Marshal(topics)
	return string(data), err
}

func storedRepositoryTopics(value string) []string {
	topics := []string{}
	if value == "" || json.Unmarshal([]byte(value), &topics) != nil || topics == nil {
		return []string{}
	}
	return topics
}
