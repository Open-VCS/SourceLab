package mirrorbridge

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// LoreCheckoutPlan is produced by native inspection of the exact revision,
// before materializing repository-controlled paths in a working checkout.
type LoreCheckoutPlan struct {
	pin  string
	tree loreTree
}

func PlanRemoteLoreCheckout(ctx context.Context, binary, bare, pin string, env []string) (LoreCheckoutPlan, error) {
	// A cached bare clone may already have the immutable metadata. Some
	// stock Lore builds fetch remaining state on demand, so fall back to the
	// same exact pin over the authorized native connection.
	tree, err := readLoreTree(ctx, binary, bare, pin, env, true)
	if err != nil && ctx.Err() == nil {
		tree, err = readLoreTree(ctx, binary, bare, pin, env, false)
	}
	if err != nil {
		return LoreCheckoutPlan{}, err
	}
	return LoreCheckoutPlan{pin: pin, tree: tree}, nil
}

// Read verifies the pinned checkout and streams regular file bytes from disk.
// The caller must keep this private checkout alive until the job is finished.
func (p LoreCheckoutPlan) Read(ctx context.Context, binary, dir, branch string, env []string) (Snapshot, error) {
	stat, err := loreStatus(ctx, binary, dir, env)
	if err != nil || stat.Revision != p.pin || stat.Branch != branch {
		return Snapshot{}, errors.New("Lore working checkout does not match the mirror pin")
	}
	return p.readFiles(ctx, dir)
}

func (p LoreCheckoutPlan) readFiles(ctx context.Context, dir string) (Snapshot, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Snapshot{}, err
	}
	defer root.Close()
	wanted := make(map[string]loreNode, len(p.tree.nodes))
	dirs := map[string]bool{}
	for _, d := range p.tree.dirs {
		dirs[d] = true
	}
	for _, n := range p.tree.nodes {
		wanted[n.Name] = n
	}
	s := Snapshot{VCS: "lore", Revision: p.pin, loreBlobs: make(map[string]loreBlob, len(p.tree.nodes)), loreDirs: p.tree.dirs}
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if name == ".lore" && d.IsDir() {
			return fs.SkipDir
		}
		if dirs[name] && d.IsDir() {
			delete(dirs, name)
			return nil
		}
		n, ok := wanted[name]
		if !ok || !d.Type().IsRegular() {
			return errors.New("unexpected entry in the pinned Lore checkout")
		}
		info, err := d.Info()
		if err != nil || info.Size() != int64(n.Size) || (info.Mode()&0o100 != 0) != (n.Mode&1 != 0) {
			return errors.New("Lore working file does not match the pinned manifest")
		}
		f := File{Path: name, DiskPath: filepath.Join(dir, filepath.FromSlash(name)), Size: int64(n.Size), Executable: n.Mode&1 != 0}
		hash, err := hashLoreBlob(ctx, func() (io.ReadCloser, error) { return root.Open(name) }, f.Size)
		if err != nil {
			return err
		}
		if pointer, err := isLoreLFSPointer(f); err != nil || pointer {
			return errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		s.Files = append(s.Files, f)
		s.loreBlobs[name] = loreBlob{n.TypeData, hash}
		delete(wanted, name)
		return nil
	})
	if err != nil {
		return Snapshot{}, err
	}
	if len(wanted) > 0 || len(dirs) > 0 {
		return Snapshot{}, errors.New("pinned Lore checkout omitted tracked files")
	}
	return s, nil
}
