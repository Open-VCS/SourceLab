// Package repoapi ports SourceLab's repository, collaborator, and Lore
// browsing/commit HTTP endpoints to the Go backend.
//
// Access control mirrors the Rust service layer: repository owners,
// repository collaborators, and teamNamespace memberships with the required
// permission all grant access. Public repositories remain readable without a
// session. Repository workspaces are always addressed by the generated UUID
// storage ID beneath the configured root; user-controlled names never become
// filesystem paths.
package repoapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/codesearch"
	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/uuidutil"
	"gorm.io/gorm"
)

// LoreCLI is the minimal Lore process boundary repoapi needs. The concrete
// lore.CLI is adapted to this interface by Register.
type LoreCLI interface {
	Create(ctx context.Context, dir, name string) (string, error)
	ID(ctx context.Context, dir string) (string, error)
	Run(ctx context.Context, dir string, offline bool, args ...string) (string, error)
}

// TokenProvider supplies a native Lore authorization token for an
// authenticated SourceLab user. repoapi passes the token to the official CLI
// as --access-token; it never logs or persists it. Implementations are
// expected to mint a short-lived, resource-free token bound to the caller so
// Lore's per-repository authorization callback applies the same ACL as the web
// surface.
type TokenProvider interface {
	LoreAccessToken(ctx context.Context, userID string) (string, error)
}

// TokenProviderFunc adapts a function to TokenProvider.
type TokenProviderFunc func(ctx context.Context, userID string) (string, error)

// LoreAccessToken implements TokenProvider.
func (f TokenProviderFunc) LoreAccessToken(ctx context.Context, userID string) (string, error) {
	return f(ctx, userID)
}

// Options configures the repository HTTP surface.
type Options struct {
	// ServiceContext cancels request-admitted background reads when the server shuts down.
	ServiceContext context.Context
	// SetCommitActivityShutdown provides the bounded drain for native and DB teardown.
	SetCommitActivityShutdown func(func(context.Context) error)

	RegistryIssuer   *ociregistry.Issuer
	CodeSearch       *codesearch.Manager
	OverviewTraffic  *overviewtraffic.Recorder
	Mirrors          *mirrorconfig.Config
	MirrorBinary     string
	MirrorManifest   func() *mirrorconfig.Config
	MirrorWorkspace  string
	MirrorSecretKey  []byte
	SetMirrorRunner  func(mirrorjob.Runner)
	SetWebhookWorker func(*repositoryhook.Service)
	// ManagedPublicCode opts into the bundled SourceLab-authenticated Lore 0.16 reader.
	ManagedPublicCode bool
	// SetNativePushHandler binds the Code wake path to a managed native bridge.
	SetNativePushHandler     func(func(context.Context, string, string))
	NativePushAvailable      func() bool
	SetMergeWorker           func(func(context.Context, func()))
	SetCIWorker              func(func(context.Context))
	SetRepositoryUsageWorker func(func(context.Context))
	SetRunnerCheckoutLookup  func(loreauth.RunnerCheckoutLookup)
	IssueRunnerCheckoutToken func(context.Context, string) (string, error)
	Configuration            *instanceconfig.Manager
	// Root is the directory holding per-repository workspaces. Each workspace is
	// named by the repository's generated storage UUID.
	Root string
	// RemoteBaseURL is the native Lore remote prefix, for example
	// "lore://127.0.0.1:41337" or "lores://lore.example.com:41337". When set,
	// repository creation provisions the repository on that server through the
	// official native transport and keeps web content on the same remote. Empty
	// preserves standalone local repository behavior.
	RemoteBaseURL string
	// ManagedWorkspaceRemote is non-nil only for the shared-port upgrade.
	ManagedWorkspaceRemote *lore.ManagedWorkspaceRemote
	// Tokens supplies the caller's native credential when RemoteBaseURL is set.
	// A loopback daemon without authentication may leave it nil; production
	// deployments must supply it so Lore enforces the same permissions as the
	// web API.
	Tokens               TokenProvider
	IssueRepositoryToken func(userID, username, jti string, expiresAt time.Time) (string, error)
	// PublicRemoteBaseURL is the externally reachable native Lore endpoint
	// advertised in repository responses, for example
	// "lore://lore.example.com:41337" or "lores://lore.example.com:41337".
	// RemoteBaseURL remains the local dial target, which is usually the
	// supervisor's loopback address and must not leak to clients. Empty leaves
	// lore_remote_url null, preserving the contract for local-only and
	// provisioning repositories.
	PublicRemoteBaseURL string

	PackageBlobs      *packageblob.Store
	PackageS3         *packageblob.S3Store
	CIArtifactS3      *packageblob.S3Store
	PackageMaxFile    int64
	PackageMaxRepo    int64
	PackageTimeout    time.Duration
	SetPackageCleanup func(func(context.Context) error)
}

// Server carries the dependencies for the repository HTTP surface.
type Server struct {
	managedWorkspaceRemote   *lore.ManagedWorkspaceRemote
	registryIssuer           *ociregistry.Issuer
	codeSearch               *codesearch.Manager
	overviewTraffic          *overviewtraffic.Recorder
	mergeQueueWorker         bool
	hooks                    *repositoryhook.Service
	packageBlobs             *packageblob.Store
	packageS3                *packageblob.S3Store
	ciArtifactS3             *packageblob.S3Store
	packageMaxFile           int64
	packageMaxRepo           int64
	packageTimeout           time.Duration
	mirrorManifest           func() *mirrorconfig.Config
	mirrorWorkspace          string
	mirrorKey                []byte
	ciVariableVault          *civariable.Vault
	mirrorWake               chan struct{}
	mirrors                  *mirrorconfig.Config
	mirrorBinary             string
	orm                      *gorm.DB
	userID                   func(*http.Request) (string, error)
	lore                     LoreCLI
	root                     string
	remote                   string
	publicRemote             string
	tokens                   TokenProvider
	configuration            *instanceconfig.Manager
	issueRepositoryToken     func(userID, username, jti string, expiresAt time.Time) (string, error)
	issueRunnerCheckoutToken func(context.Context, string) (string, error)
	browseSyncs              browseSyncs
	branchUpdates            *branchUpdates
	publicCode               *publicCodeCache
	nativePushAvailable      func() bool
	languageCache            languageCache
	usageMeasurements        repositoryUsageMeasurements
	lastChangeCache          lastChangeCache
	commitActivity           *commitActivityCache
	reviewFiles              reviewFilesCache
}

// Register attaches repository, collaborator, and Lore browse/commit routes to
// mux.
//
// cli is the concrete Lore CLI owned by internal/lore. It is adapted at
// runtime so repoapi keeps compiling while the CLI surface gains Run.
func Register(
	mux *http.ServeMux,
	db *sql.DB,
	userID func(*http.Request) (string, error),
	cli lore.CLI,
	root string,
) {
	var boundary LoreCLI
	if candidate, ok := any(cli).(LoreCLI); ok {
		boundary = candidate
	}
	RegisterWithCLI(mux, db, userID, boundary, root)
}

// RegisterWithCLI is the explicit seam used by tests and by callers that
// already have a LoreCLI implementation. It keeps standalone local
// repositories; use RegisterWithOptions to attach a native Lore remote.
func RegisterWithCLI(
	mux *http.ServeMux,
	db *sql.DB,
	userID func(*http.Request) (string, error),
	cli LoreCLI,
	root string,
) {
	RegisterWithOptions(mux, db, userID, cli, Options{Root: root})
}

// RegisterWithOptions attaches the repository surface with an explicit
// configuration. Production callers that supervise loreserver should set
// RemoteBaseURL to the daemon's native gRPC/QUIC address and Tokens to a
// per-caller credential source.
func RegisterWithOptions(
	mux *http.ServeMux,
	db *sql.DB,
	userID func(*http.Request) (string, error),
	cli LoreCLI,
	opts Options,
) *Server {
	server := &Server{
		managedWorkspaceRemote: opts.ManagedWorkspaceRemote,
		registryIssuer:         opts.RegistryIssuer,
		codeSearch:             opts.CodeSearch,
		overviewTraffic:        opts.OverviewTraffic,
		mirrorManifest:         opts.MirrorManifest,
		mirrorWorkspace:        opts.MirrorWorkspace,
		mirrorKey:              deriveMirrorKey(opts.MirrorSecretKey),
		ciVariableVault:        civariable.NewVault(opts.MirrorSecretKey),
		mirrors:                opts.Mirrors, mirrorBinary: opts.MirrorBinary,
		userID:                   userID,
		lore:                     cli,
		root:                     opts.Root,
		remote:                   strings.TrimRight(strings.TrimSpace(opts.RemoteBaseURL), "/"),
		publicRemote:             strings.TrimRight(strings.TrimSpace(opts.PublicRemoteBaseURL), "/"),
		tokens:                   opts.Tokens,
		configuration:            opts.Configuration,
		issueRepositoryToken:     opts.IssueRepositoryToken,
		issueRunnerCheckoutToken: opts.IssueRunnerCheckoutToken,
		packageBlobs:             opts.PackageBlobs,
		packageS3:                opts.PackageS3,
		ciArtifactS3:             opts.CIArtifactS3,
		packageMaxFile:           opts.PackageMaxFile,
		packageMaxRepo:           opts.PackageMaxRepo,
		packageTimeout:           opts.PackageTimeout,
		commitActivity:           newCommitActivityCache(opts.ServiceContext),
	}
	if opts.SetCommitActivityShutdown != nil {
		opts.SetCommitActivityShutdown(server.commitActivity.shutdown)
	}
	if db != nil {
		orm, err := store.OpenGORMFromDB(db)
		if err != nil {
			panic(fmt.Errorf("repoapi: initialize gorm store: %w", err))
		}
		server.orm = orm
	}

	if opts.SetRepositoryUsageWorker != nil && server.canRunRepositoryUsageWorker() {
		opts.SetRepositoryUsageWorker(server.runRepositoryUsageWorker)
	}

	if server.packageBlobs != nil && opts.SetPackageCleanup != nil {
		opts.SetPackageCleanup(server.cleanPackageObjects)
	}

	if (opts.Mirrors != nil || opts.MirrorWorkspace != "") && opts.SetMirrorRunner != nil {
		server.mirrorWake = make(chan struct{}, 1)
		opts.SetMirrorRunner(mirrorjob.Runner{DB: server.orm, Open: server.openMirror, Wake: server.mirrorWake, Paused: server.mirrorPolicyPaused, RespectScopedPause: true})
	}
	if opts.ManagedPublicCode && server.canRunRepositoryUsageWorker() {
		server.publicCode = newPublicCodeCache(opts.ServiceContext)
	}
	if opts.SetNativePushHandler != nil && server.remote != "" && server.tokens != nil && server.lore != nil {
		server.branchUpdates = newBranchUpdates()
		server.nativePushAvailable = opts.NativePushAvailable
		opts.SetNativePushHandler(server.NoteNativeBranchPush)
	}
	server.registerCodeSearch(mux)
	server.registerMirrors(mux)
	server.registerReviewSuggestions(mux)
	server.registerRepositoryMetadata(mux)
	server.registerLabelBots(mux)
	server.registerPersonalProfiles(mux)
	server.registerFileLocks(mux)
	if server.configureMergeQueue(mux) && opts.SetMergeWorker != nil {
		server.mergeQueueWorker = true
		opts.SetMergeWorker(server.runMergeQueue)
	}

	mux.HandleFunc("GET /api/v1/projects/{project_id}/repos", server.listProjectRepositories)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/repos", server.createRepository)
	mux.HandleFunc("GET /api/v1/repos/by-path/{owner}/{slug}", server.getRepositoryByPath)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}", server.getRepository)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/report", server.reportRepository)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/open-counts", server.repositoryNavigationCounts)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}", server.updateRepository)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}", server.deleteRepository)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/permissions", server.getRepositoryPermissions)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/releases", server.listReleases)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/releases", server.publishRelease)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/releases/{release_id}", server.editRelease)
	server.hooks = repositoryhook.New(server.orm, opts.MirrorSecretKey)
	server.hooks.PauseDeliveryWhen(func() bool { return instanceconfig.WebhookDeliveryPaused(server.configuration) })
	server.configureBranchHooks()
	if opts.SetWebhookWorker != nil {
		opts.SetWebhookWorker(server.hooks)
	}
	server.registerWebhooks(mux)
	server.registerSystemHooks(mux)
	server.registerRepositoryTemplates(mux)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/audit-log", server.repositoryAuditLog)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/packages", server.listPackages)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/packages", server.publishPackage)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/packages/{package_id}", server.removePackage)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/package-download", server.downloadPackage)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/settings", server.getRepositorySettings)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/watch", server.repositoryWatch)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/watch", server.repositoryWatch)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/watch", server.repositoryWatch)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/custom-properties", server.getCustomProperties)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/custom-properties", server.replaceCustomProperties)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/icon", server.getRepositoryIcon)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/icon", server.putRepositoryIcon)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/icon", server.deleteRepositoryIcon)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/usage", server.getRepositoryUsage)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/activity", server.getRepositoryActivity)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/languages", server.getRepositoryLanguages)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pull-settings", server.getPullSettings)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/pull-settings", server.patchPullSettings)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/access-tokens", server.listRepositoryTokens)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/access-tokens", server.createRepositoryToken)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/access-tokens/{token_id}", server.revokeRepositoryToken)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/archive", server.archiveRepository)
	server.registerRepositoryInventory(mux)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/unarchive", server.unarchiveRepository)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/transfer", server.transferRepository)
	mux.HandleFunc("GET /api/v1/user/repos", server.listUserRepositories)
	mux.HandleFunc("GET /api/v1/users/search", server.searchRegisteredUsers)
	mux.HandleFunc("GET /api/v1/search/repositories", server.searchRepositories)
	mux.HandleFunc("GET /api/v1/search/work", server.searchWork)

	mux.HandleFunc("GET /api/v1/repos/{repo_id}/collaborators", server.listCollaborators)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/collaborators", server.addCollaborator)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/collaborators/{user_id}", server.updateCollaborator)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/collaborators/{user_id}", server.removeCollaborator)

	mux.HandleFunc("GET /api/v1/repos/{repo_id}/last-changes", server.getLastChanges)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/tree", server.getTree)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/overview-traffic", server.getOverviewTraffic)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branches", server.listWorkbenchBranches)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branch-catalog", server.branchCatalog)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branches/{branch_id}/tip", server.branchTip)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branches/{branch_id}/updates", server.waitBranchUpdate)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branches/{branch_id}/actions", server.branchActionInfo)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/branches/{branch_id}/archive", server.archiveWorkbenchBranch)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/branches/{branch_id}/protection", server.setWorkbenchBranchProtection)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/branches/{branch_id}/snapshot", server.downloadBranchSnapshot)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/branches", server.createWorkbenchBranch)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/find-files", server.findWorkbenchFiles)
	mux.HandleFunc("GET "+PreviewPluginsPath, server.getPreviewPlugins)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/media-preview", server.getMediaPreview)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/glb-preview", server.getGLBPreview)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/unreal-metadata-preview", server.getUnrealMetadataPreview)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/star", server.workbenchStar)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pulls", server.listWorkbenchPulls)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/file", server.getFile)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/raw", server.getRawFile)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/history", server.getHistory)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/compare", server.getCompare)
	mux.HandleFunc("GET /api/v1/public/repositories/{repo_id}/pulls/{id}/compare", server.publicPullCompare)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/commit-details", server.getCommitChanges)
	server.registerRegistryCredentials(mux)
	if server.remote != "" && server.tokens != nil {
		mux.HandleFunc("GET /api/v1/repos/{repo_id}/wiki", server.getWikiHome)
		mux.HandleFunc("GET /api/v1/repos/{repo_id}/wiki-attachment", server.downloadWikiAttachment)
		mux.HandleFunc("POST /api/v1/repos/{repo_id}/wiki", server.createWikiHome)
		mux.HandleFunc("PUT /api/v1/repos/{repo_id}/wiki", server.updateWikiHome)
		mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/wiki", server.setWikiEnabled)
	}
	server.registerRevisionStatuses(mux)
	server.registerCIQueue(mux)
	if opts.SetRunnerCheckoutLookup != nil {
		opts.SetRunnerCheckoutLookup(server)
	}
	if opts.SetCIWorker != nil {
		opts.SetCIWorker(server.runCIObserver)
	}
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pull-branches", server.listPullBranches)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/pulls", server.createPull)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pulls/{id}/conflicts", server.pullConflictStatus)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pulls/{id}/merge", server.pullMergeStatus)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/pulls/{id}/merge", server.mergePull)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/pulls/{id}/refresh-mirror", server.refreshMirrorResolution)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pulls/{id}/resolve-conflicts", server.mirrorConflictEditor)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/pulls/{id}/resolve-conflicts", server.mirrorConflictEditor)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/pulls/{id}/refresh-source", server.refreshPullSource)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/pulls/{id}/source-status", server.pullSourceStatus)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/readme", server.getReadme)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/commit", server.commitFiles)
	return server
}

// caller resolves the authenticated user. Optional callers receive an empty
// user ID and no error when no session is present.
func (s *Server) caller(w http.ResponseWriter, r *http.Request, required bool) (string, bool) {
	id, err := s.userID(r)
	if err == nil && id != "" {
		return id, true
	}
	if required {
		writeError(w, r, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	return "", true
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

func fail(w http.ResponseWriter, r *http.Request, status int, message string) {
	writeError(w, r, status, message)
}

func writeError(w http.ResponseWriter, _ *http.Request, status int, message string) {
	httpjson.WriteError(w, status, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpjson.WriteJSON(w, status, body)
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	return decoder.Decode(target)
}

func isUUID(value string) bool {
	return uuidutil.ValidHyphenated(value)
}

func validVisibility(value string) bool {
	return value == "public" || value == "private"
}

func validCollaboratorRole(value string) bool {
	return value == "read" || value == "write" || value == "admin"
}

// validRepositoryPath mirrors the domain RepositoryPath invariant: relative,
// forward-slash separated, with no empty, "." or ".." components.
func validRepositoryPath(path string) bool {
	if path == "" || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "\\") || strings.Contains(path, "\\") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func normalizeError(err error) *apiError {
	var api *apiError
	if errors.As(err, &api) {
		return api
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &apiError{status: http.StatusNotFound, message: "not found"}
	}
	return &apiError{status: http.StatusInternalServerError, message: "internal error"}
}
