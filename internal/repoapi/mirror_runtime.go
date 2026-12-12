package repoapi

import (
	"context"

	"github.com/Open-VCS/VersionLab/internal/mirrorconfig"
	"github.com/Open-VCS/VersionLab/internal/mirrorjob"
)

func (s *Server) openLoreMirror(ctx context.Context, root string, peer mirrorconfig.Peer, secret string) (mirrorjob.Endpoint, func(), error) {
	return mirrorjob.OpenLoreEndpoint(ctx, root, s.mirrorBinary, mirrorjob.LoreRemote{
		URL: peer.URL, AllowedOrigin: peer.AllowedOrigin, Branch: peer.Branch,
		RepositoryID: peer.NativeID, Token: secret, CAFile: peer.CAFile,
	})
}
