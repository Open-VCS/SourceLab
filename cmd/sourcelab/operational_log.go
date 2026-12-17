package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

type operationalLog struct {
	text   io.Writer
	json   *slog.Logger
	format func() string
}

func newOperationalLog(cfg config, out io.Writer) operationalLog {
	return operationalLog{
		text: out,
		json: slog.New(slog.NewJSONHandler(out, nil)),
		format: func() string {
			return lookupRuntimeSetting(cfg.configuration, "logging.format", "text", "SOURCELAB_LOG_FORMAT")
		},
	}
}

// Only the specific methods below supply events. Each emits a fixed human
// message and a bounded set of attributes; never pass an arbitrary error,
// request, path, third-party output, or secret to the structured logger.
func (l operationalLog) emit(level slog.Level, name, message string, attrs ...slog.Attr) {
	if l.format() == "json" {
		fields := make([]slog.Attr, 1, 1+len(attrs))
		fields[0] = slog.String("event", name)
		fields = append(fields, attrs...)
		l.json.LogAttrs(context.Background(), level, message, fields...)
		return
	}
	fmt.Fprintln(l.text, "sourcelab:", message)
}

func (l operationalLog) loreReady(tls bool) {
	transport := "plaintext"
	if tls {
		transport = "tls"
	}
	l.emit(slog.LevelInfo, "lore.ready", "Lore ready ("+transport+")",
		slog.String("transport", transport))
}

func (l operationalLog) sharedLoreReady(port uint16) {
	l.emit(slog.LevelInfo, "lore.shared_port.ready", "Shared Lore TCP and authentication routes passed readiness", slog.Int("port", int(port)))
}

func (l operationalLog) loreStartFailed(err error) {
	l.emit(slog.LevelError, "lore.start_failed", "Lore startup failed",
		slog.String("reason", operationalFailure(err)))
}

func (l operationalLog) stopped(err error) {
	if err != nil {
		l.emit(slog.LevelError, "service.stopped", "service stopped with an error",
			slog.String("outcome", "failed"), slog.String("reason", operationalFailure(err)))
		return
	}
	l.emit(slog.LevelInfo, "service.stopped", "service stopped",
		slog.String("outcome", "clean"))
}

func (l operationalLog) databaseBackup(independent bool, ran bool, err error) {
	kind, label := "scheduled_database", "scheduled database backup"
	if independent {
		kind, label = "independent_database", "automatic database backup"
	}
	if err != nil {
		l.emit(slog.LevelError, "backup.finished", label+" reported an error; see backup status",
			slog.String("kind", kind), slog.String("outcome", "error"),
			slog.String("reason", operationalFailure(err)))
	} else if ran {
		l.emit(slog.LevelInfo, "backup.finished", label+" verified",
			slog.String("kind", kind), slog.String("outcome", "verified"))
	}
}

func operationalFailure(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, loreserver.ErrShutdownTimeout):
		return "timeout"
	case errors.Is(err, os.ErrPermission):
		return "permission_denied"
	case errors.Is(err, os.ErrNotExist):
		return "required_file_unavailable"
	case errors.Is(err, loreserver.ErrTLSRequired):
		return "tls_required"
	default:
		return "operation_failed"
	}
}

func (l operationalLog) mirrorFailed(status string, stage mirrorbridge.LoreStageDiagnostic) {
	// Only statuses defined by the runner are emitted. Unknown future
	// statuses get a generic value rather than leaking arbitrary text.
	switch status {
	case "mirror_setup_failed", "network_policy_blocked", "lfs_origin_required",
		"lfs_tracking_removed", "lfs_object_invalid", "lfs_transfer_failed", "lfs_dns_failed",
		"git_dns_failed", "git_tls_failed", "git_http_rejected", "git_https_failed",
		"git_tree_unsupported", "local_read_failed", "local_tip_unavailable",
		"local_checkout_failed", "local_empty_directory_conflict",
		"local_manifest_unsupported_node", "local_manifest_path_conflict",
		"local_manifest_failed", "local_snapshot_failed", "local_publish_failed",
		"local_publish_candidate_failed", "local_publish_candidate_pin_failed", "local_publish_candidate_stage_failed",
		"local_publish_candidate_fs_full", "local_publish_candidate_fs_denied",
		"local_publish_candidate_fs_failed", "local_publish_candidate_lore_stage_failed",
		"local_publish_candidate_commit_failed", "local_publish_candidate_verify_failed",
		"local_publish_push_unconfirmed", "local_publish_unverified":
	default:
		status = "sync_failed"
	}
	message := "mirror run failed (" + status + ")"
	if status == "local_publish_candidate_lore_stage_failed" && stage.Code != 0 {
		attrs := []slog.Attr{slog.String("reason", status), slog.Int64("lore_error_code", int64(stage.Code))}
		message = fmt.Sprintf("%s [Lore error %d]", message, stage.Code)
		if stage.CaseRename {
			attrs = append(attrs, slog.String("lore_stage_reason", "case_rename"))
			message += " [case rename rejected]"
		}
		l.emit(slog.LevelWarn, "mirror.run_failed", message, attrs...)
		return
	}
	l.emit(slog.LevelWarn, "mirror.run_failed", message, slog.String("reason", status))
}

func (l operationalLog) workerUnavailable(mirror bool) {
	component := "webhook"
	message := "repository webhook worker could not access persistent state"
	if mirror {
		component = "mirror"
		message = "mirror scheduler could not access persistent job state"
	}
	l.emit(slog.LevelWarn, "worker.state_unavailable", message, slog.String("component", component))
}

func (l operationalLog) branchObservationUnavailable() {
	l.emit(slog.LevelWarn, "webhook.branch_observation_unavailable",
		"repository webhook could not confirm a complete native branch snapshot or persist observation state")
}

func (l operationalLog) mergeQueueUnavailable() {
	l.emit(slog.LevelWarn, "merge_queue.state_unavailable", "background pull request worker could not load or persist a merge receipt")
}

func (l operationalLog) usageTrendUnavailable() {
	l.emit(slog.LevelWarn, "usage_trends.sample_unavailable", "daily instance usage counts could not be read or saved")
}

func (l operationalLog) workEmailQueueUnavailable() {
	l.emit(slog.LevelWarn, "work_email.state_unavailable", "watched issue email queue could not read or persist its state")
}
