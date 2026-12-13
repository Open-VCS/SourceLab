package lore

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const maxWorkspaceConfig = 32 << 10

// ManagedWorkspaceRemote upgrades the loopback address in an existing
// SourceLab-owned checkout to the TLS router's configured address. It is
// never used for external clients, mirror peers or disposable user clones.
type ManagedWorkspaceRemote struct {
	root, target string
	mu           sync.Mutex
}

func NewManagedWorkspaceRemote(root, target string) *ManagedWorkspaceRemote {
	return &ManagedWorkspaceRemote{root: root, target: target}
}

// Ensure checks the configuration on use. Uninitialised managed workspaces
// retain normal handling; a recognised old endpoint is replaced only after
// the on-disk repository identity matches the authoritative binding.
func (m *ManagedWorkspaceRemote) Ensure(storageID, repositoryID string) error {
	if m == nil || repositoryID == "" {
		return nil
	}
	if _, err := uuid.Parse(storageID); err != nil {
		return errors.New("invalid managed workspace identity")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	root, err := os.OpenRoot(m.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(storageID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("invalid managed workspace directory")
	}
	workspace, err := root.OpenRoot(storageID)
	if err != nil {
		return err
	}
	defer workspace.Close()
	info, err = workspace.Lstat(".lore")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("invalid managed Lore metadata directory")
	}
	metadata, err := workspace.OpenRoot(".lore")
	if err != nil {
		return err
	}
	defer metadata.Close()
	raw, mode, err := readWorkspaceFile(metadata, "config.toml", maxWorkspaceConfig)
	if err != nil {
		return err
	}
	next, err := replaceManagedWorkspaceRemote(raw, m.target)
	if err != nil || next == nil {
		return err
	}
	id, _, err := readWorkspaceFile(metadata, "id", 16)
	if err != nil || len(id) != 16 || !strings.EqualFold(hex.EncodeToString(id), repositoryID) {
		return errors.New("managed Lore workspace identity does not match repository")
	}
	return writeWorkspaceConfig(metadata, next, mode)
}

func readWorkspaceFile(root *os.Root, name string, limit int64) ([]byte, os.FileMode, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, 0, errors.New("invalid managed Lore workspace metadata file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, 0, errors.New("cannot read managed Lore workspace metadata")
	}
	return raw, info.Mode().Perm(), nil
}

func replaceManagedWorkspaceRemote(raw []byte, target string) ([]byte, error) {
	var config struct {
		Remote string `toml:"remote_url"`
	}
	if err := toml.Unmarshal(raw, &config); err != nil {
		return nil, errors.New("invalid managed Lore workspace config")
	}
	if config.Remote == target {
		return nil, nil
	}
	previous, err := url.Parse(config.Remote)
	if err != nil || (previous.Scheme != "lore" && previous.Scheme != "lores") ||
		previous.User != nil || previous.RawQuery != "" || previous.ForceQuery || previous.Fragment != "" ||
		(previous.Path != "" && previous.Path != "/") {
		return nil, errors.New("unrecognized managed Lore workspace endpoint")
	}
	host := previous.Hostname()
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("managed Lore workspace is pinned to another endpoint")
	}

	// Use the TOML parser's source range to update only the one persisted
	// scalar, keeping comments, other values and formatting intact.
	var parser unstable.Parser
	parser.Reset(raw)
	for parser.NextExpression() {
		node := parser.Expression()
		if node.Kind == unstable.Table || node.Kind == unstable.ArrayTable {
			break
		}
		if node.Kind != unstable.KeyValue {
			continue
		}
		key := node.Key()
		if !key.Next() || string(key.Node().Data) != "remote_url" || key.Next() {
			continue
		}
		value := node.Value()
		from, length := int(value.Raw.Offset), int(value.Raw.Length)
		if value.Kind != unstable.String || length == 0 || from+length > len(raw) {
			break
		}
		next := bytes.Join([][]byte{raw[:from], []byte(strconv.Quote(target)), raw[from+length:]}, nil)
		if err := toml.Unmarshal(next, &config); err == nil && config.Remote == target {
			return next, nil
		}
		break
	}
	return nil, errors.New("unable to update the managed Lore workspace address")
}

func writeWorkspaceConfig(root *os.Root, data []byte, mode os.FileMode) error {
	temp := ".sourcelab-config-" + uuid.NewString()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	return root.Rename(temp, "config.toml")
}
