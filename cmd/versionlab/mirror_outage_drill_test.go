package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
)

// Extend the authenticated two-way baseline with a real loss of the
// destination listener and wall-clock scheduler retry, not a simulated error.
func runLiveLoreMirrorOutage(t *testing.T, binary string, src, dst mirrorInstance, fromURL, toURL,
	mirrorsPath, jobID, home, dstOwnerHome, dstCheckout string,
) {
	db, err := store.Open(t.Context(), "sqlite://"+src.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	type checkpoint struct {
		status, digest, commonLocal, review string
		lastRun, due, lease                 int64
		failures                            int
	}
	read := func() checkpoint {
		t.Helper()
		var result checkpoint
		err := db.QueryRowContext(t.Context(), `SELECT status, common_snapshot, common_local_revision, review_id,
			last_run, next_due, lease_until, failures FROM repository_mirror_jobs WHERE id=?`, jobID).
			Scan(&result.status, &result.digest, &result.commonLocal, &result.review,
				&result.lastRun, &result.due, &result.lease, &result.failures)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	wait := func(want string, after int64, budget time.Duration) checkpoint {
		t.Helper()
		until := time.Now().Add(budget)
		var state checkpoint
		for time.Now().Before(until) && t.Context().Err() == nil {
			state = read()
			if state.status == want && state.lastRun >= after && state.lease == 0 {
				return state
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("mirror did not reach %s within %s; last status %s (failures=%d)", want, budget, state.status, state.failures)
		return checkpoint{}
	}
	baseline := read()
	if baseline.status != "synced" || baseline.digest == "" || baseline.commonLocal == "" ||
		baseline.lastRun == 0 || baseline.lease != 0 || baseline.failures != 0 || baseline.review != "" {
		t.Fatal("outage requires a settled, clean two-way baseline")
	}

	tip := func(label, workspace, authHome, ca string) string {
		t.Helper()
		raw, err := e2eLoreRunErr(binary, workspace, authHome, ca, "--json", "--non-interactive", "--remote", "branch", "info", "main")
		if err != nil {
			t.Fatalf("could not verify %s tip: %v", label, err)
		}
		return mirrorField(t, raw, "branchInfo", "latestRemote")
	}
	dstBefore := tip("destination before outage", dstCheckout, dstOwnerHome, dst.ca)
	fingerprint := func(path string) [32]byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			t.Fatal("missing persisted fixture identity material")
		}
		return sha256.Sum256(data)
	}
	authKey := filepath.Join(dst.root, "lore-signing-key.pem")
	signingBefore, caBefore := fingerprint(authKey), fingerprint(dst.ca)
	srcWriterHome, srcCheckout := filepath.Join(home, "outage-writer"), filepath.Join(home, "outage-source")
	mirrorLogin(t, binary, home, srcWriterHome, src.ca, src.webURL, fromURL, src.owner.createManagedToken(t, "fixture outage source writer"))
	mirrorCLI(t, binary, home, srcWriterHome, src.ca, "clone", fromURL, srcCheckout)
	if before := tip("source before outage", srcCheckout, srcWriterHome, src.ca); before != baseline.commonLocal {
		t.Fatalf("source tip does not match the settled baseline %s", before)
	}

	dst.stop()
	if t.Failed() {
		t.Fatal("destination did not shut down cleanly")
	}
	dialer := net.Dialer{Timeout: time.Second}
	address, ok := strings.CutPrefix(dst.loreURL, "lores://")
	if !ok {
		t.Fatal("outage fixture requires a local native TLS endpoint")
	}
	if conn, err := dialer.DialContext(t.Context(), "tcp", address); err == nil {
		_ = conn.Close()
		t.Fatal("destination native endpoint still accepts connections")
	}
	offlineAsset := append([]byte{0, 255}, []byte("source edit during the fixture outage")...)
	mirrorWrite(t, filepath.Join(srcCheckout, "outage.dat"), offlineAsset)
	mirrorCLI(t, binary, srcCheckout, srcWriterHome, src.ca, "stage", "outage.dat")
	mirrorCLI(t, binary, srcCheckout, srcWriterHome, src.ca, "commit", "Source edit during destination outage")
	mirrorCLI(t, binary, srcCheckout, srcWriterHome, src.ca, "push")
	sourceNew := tip("source after offline edit", srcCheckout, srcWriterHome, src.ca)
	if sourceNew == baseline.commonLocal {
		t.Fatal("source edit did not advance the source branch")
	}

	outageStart := time.Now()
	code, _ := src.owner.request(t, http.MethodPost, mirrorsPath+"/"+jobID+"/run", nil)
	if code != http.StatusAccepted {
		t.Fatalf("mirror run during outage was not queued: HTTP %d", code)
	}
	const downStatus = "mirror_setup_failed"
	failed := wait(downStatus, outageStart.Unix(), 35*time.Second)
	if failed.failures != 1 || failed.due-failed.lastRun != 60 ||
		failed.digest != baseline.digest || failed.commonLocal != baseline.commonLocal || failed.review != "" {
		t.Fatal("remote failure did not preserve baseline and schedule a fresh one-minute backoff")
	}
	code, body := src.owner.request(t, http.MethodGet, mirrorsPath, nil)
	var browser struct {
		Mirrors []struct {
			ID, Status string
			Running    bool
			NextDue    int64 `json:"next_due"`
		}
	}
	if code != http.StatusOK || json.Unmarshal(body, &browser) != nil || len(browser.Mirrors) != 1 ||
		browser.Mirrors[0].ID != jobID || browser.Mirrors[0].Status != downStatus ||
		browser.Mirrors[0].Running || browser.Mirrors[0].NextDue != failed.due {
		t.Fatalf("repository settings API did not report the scheduled remote failure: HTTP %d", code)
	}
	if tip("source after failed mirror", srcCheckout, srcWriterHome, src.ca) != sourceNew {
		t.Fatal("failed mirror altered the source pin")
	}

	peerBack := time.Now()
	_ = startMirrorProcess(t, dst.root, dst.webURL, filepath.Join(dst.root, "versionlab.toml"))
	if time.Now().Unix() >= failed.due {
		t.Fatal("fixture destination took too long to return before retry")
	}
	if fingerprint(authKey) != signingBefore || fingerprint(dst.ca) != caBefore {
		t.Fatal("fixture restart changed the Lore signing key or native CA")
	}
	if tip("destination after restart", dstCheckout, dstOwnerHome, dst.ca) != dstBefore {
		t.Fatal("destination restart did not preserve the original pinned history")
	}
	// Do not call Run now, alter the SQL clock, or restart the source worker.
	// A real restore with the existing schedule must retry on its own.
	recovered := wait("synced", failed.due, 95*time.Second)
	if recovered.failures != 0 || recovered.review != "" || recovered.commonLocal != sourceNew ||
		recovered.digest == "" || recovered.digest == baseline.digest || recovered.due-recovered.lastRun != 3600 {
		t.Fatal("automatic retry did not clear backoff and advance the common checkpoint")
	}
	dstAfter := tip("destination after recovery", dstCheckout, dstOwnerHome, dst.ca)
	if dstAfter == dstBefore || tip("source after recovery", srcCheckout, srcWriterHome, src.ca) != sourceNew {
		t.Fatal("recovery did not advance only the destination")
	}
	final := filepath.Join(home, "outage-recovered-target")
	mirrorCLI(t, binary, home, dstOwnerHome, dst.ca, "clone", toURL, final, "--revision", dstAfter)
	contentPaths := map[string][]byte{
		"outage.dat": offlineAsset, "reverse.txt": []byte("reverse direction"),
		"payload.dat": []byte("native\x00binary snapshot\xff"),
	}
	for name, expected := range contentPaths {
		if raw, err := os.ReadFile(filepath.Join(final, name)); err != nil || !bytes.Equal(raw, expected) {
			t.Fatalf("recovered destination pin does not contain %s", name)
		}
	}
	// A stock clone pinned to one revision need not download older states;
	// read the current entry's exact parent, then clone that pin separately.
	history := mirrorCLI(t, binary, final, dstOwnerHome, dst.ca, "--offline", "history", "--oneline", "1")
	var parent string
	for _, line := range strings.Split(history, "\n") {
		var event struct {
			Tag  string `json:"tagName"`
			Data struct {
				Revision string
				Parent   [2]string
			}
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Tag == "revisionHistoryEntry" && event.Data.Revision == dstAfter {
			parent = event.Data.Parent[0]
		}
	}
	if parent != dstBefore {
		t.Fatal("recovery replaced rather than appended to the original destination history")
	}
	former := filepath.Join(home, "outage-historical-target")
	mirrorCLI(t, binary, home, dstOwnerHome, dst.ca, "clone", toURL, former, "--revision", dstBefore)
	if bytes, err := os.ReadFile(filepath.Join(former, "reverse.txt")); err != nil || string(bytes) != "reverse direction" {
		t.Fatal("pre-outage native pin is no longer readable after recovery")
	}
	if _, err := os.Stat(filepath.Join(former, "outage.dat")); !os.IsNotExist(err) {
		t.Fatal("pre-outage native pin unexpectedly contains the new asset")
	}
	t.Logf("destination unreachable; sanitized failure after %s; persisted 60s backoff; timer recovered %s after restarting destination; source pin and destination ancestry preserved",
		time.Unix(failed.lastRun, 0).Sub(outageStart.Truncate(time.Second)), time.Since(peerBack).Round(time.Second))
}
