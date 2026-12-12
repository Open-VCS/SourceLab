package instanceconfig

import (
	"errors"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/loreserver"
)

var loreStorageSettings = []Setting{
	{Key: "lore_storage.backend", Label: "Lore repository storage backend", Description: "Store native Lore repositories on disk or use the official S3 and DynamoDB plugin.", Default: "local", Choices: []string{"local", "aws"}, Validate: oneOf("local", "aws"), Env: []string{"SOURCELAB_LORE_STORAGE_BACKEND"}, Restart: true, DeploymentReason: "Changing backends does not migrate repositories. Configure AWS storage before creating repositories."},
	loreStorageString("s3_bucket", "S3 bucket", "Dedicated bucket for Lore's immutable repository data."),
	loreStorageString("s3_region", "S3 region", "Region used to sign Lore's S3 requests."),
	loreStorageString("s3_endpoint", "S3 endpoint", "HTTPS origin for an S3-compatible provider. Empty uses AWS."),
	{Key: "lore_storage.s3_force_path_style", Label: "Use path-style S3 requests", Description: "Enable when your S3-compatible endpoint does not use bucket subdomains.", Default: false, Env: []string{"SOURCELAB_LORE_STORAGE_S3_FORCE_PATH_STYLE"}, Restart: true, DeploymentReason: "The managed Lore server sets its addressing style at startup."},
	loreStorageString("dynamodb_region", "DynamoDB region", "Region used to sign Lore's DynamoDB requests."),
	loreStorageString("dynamodb_endpoint", "DynamoDB endpoint", "HTTPS origin for an alternative DynamoDB endpoint. Empty uses AWS."),
	loreStorageString("fragments_table", "Fragment associations table", "DynamoDB table for repository and fragment associations."),
	loreStorageString("fragment_state_table", "Fragment state table", "DynamoDB table for immutable fragment state."),
	loreStorageString("mutable_table", "Mutable repository state table", "DynamoDB table for branch pointers and mutable repository metadata."),
	loreStorageString("locks_table", "Lore locks table", "DynamoDB table for native file locks."),
}

func loreStorageString(key, label, description string) Setting {
	return Setting{Key: "lore_storage." + key, Label: label, Description: description, Default: "",
		Env: []string{"SOURCELAB_LORE_STORAGE_" + strings.ToUpper(key)}, Restart: true,
		DeploymentReason: "Lore opens the configured storage target at startup. Changing the target does not migrate data."}
}

// LoreAWSStore returns nil for the default filesystem backend.
func LoreAWSStore(values map[string]any) *loreserver.AWSStoreConfig {
	if values["lore_storage.backend"] != "aws" {
		return nil
	}
	str := func(key string) string { v, _ := values["lore_storage."+key].(string); return v }
	pathStyle, _ := values["lore_storage.s3_force_path_style"].(bool)
	return &loreserver.AWSStoreConfig{
		Bucket: str("s3_bucket"), S3Region: str("s3_region"), S3Endpoint: str("s3_endpoint"), ForcePathStyle: pathStyle,
		DynamoRegion: str("dynamodb_region"), DynamoEndpoint: str("dynamodb_endpoint"),
		Fragments: str("fragments_table"), FragmentState: str("fragment_state_table"),
		Mutable: str("mutable_table"), Locks: str("locks_table"),
	}
}

func validateLoreStorage(values map[string]any) error {
	cfg := LoreAWSStore(values)
	if cfg == nil {
		return nil
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if values["backups.enabled"] == true && values["backups.scope"] == "full" {
		return errors.New("full scheduled backups cannot include AWS Lore storage; use database-only scheduling and back up the Lore bucket and DynamoDB tables separately")
	}
	return nil
}
