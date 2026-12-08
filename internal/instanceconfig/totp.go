package instanceconfig

import "github.com/Open-VCS/SourceLab/internal/mfa"

func validateTOTPEncryptionKey(v any) error { _, e := mfa.Key(v.(string)); return e }
