package instanceconfig

import "github.com/Open-VCS/VersionLab/internal/mfa"

func validateTOTPEncryptionKey(v any) error { _, e := mfa.Key(v.(string)); return e }
