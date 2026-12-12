package backup

import "encoding/json"

// readArchivedVersion accepts the old version field without rewriting the
// manifest or archive. All other archive validation still runs on the result.
func readArchivedVersion(data []byte, destination any, version *string) error {
	if err := json.Unmarshal(data, destination); err != nil || *version != "" {
		return err
	}
	var legacy struct {
		Version string `json:"sourcelab_version"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	*version = legacy.Version
	return nil
}
