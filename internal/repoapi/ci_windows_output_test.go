package repoapi

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
)

func TestOfficialWindowsPinnedAttachments(t *testing.T) {
	f, native, work := windowsNativeRunnerFixture(t)
	const plan = "version: 1\nsteps: [[build], [verify]]\n"
	native.commit(work, ".sourcelab-ci.yml", plan)
	tip := native.get(work, "main", true)
	native.run(work, "--remote", "branch", "protect", tip.ID)
	api := "/api/v1/repos/" + f.repoID + "/ci-runners"
	owner := f.seed.OwnerID
	reg := map[string]any{"branch_id": tip.ID, "context": "windows/outputs", "expires_in_days": 1, "pipeline_protocol": ciWindowsPipeline, "pipeline_output": ciWindowsOutput}
	var registration struct{ ID, Token string }
	if err := json.Unmarshal([]byte(f.request(t, "POST", api, owner, reg, 201)), &registration); err != nil || registration.Token == "" {
		t.Fatal("registration failed")
	}
	jobs := api + "/" + registration.ID + "/jobs"
	pin := map[string]string{"branch_id": tip.ID, "revision": tip.Latest}
	f.request(t, "POST", jobs, owner, pin, 201)
	call := func(payload map[string]string, sendOutput bool, want int) map[string]string {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest("POST", CIWorkerPath, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+registration.Token)
		req.Header.Set(ciWindowsHeader, "1")
		if sendOutput {
			req.Header.Set(ciWindowsOutputHeader, ciWindowsOutput)
		}
		rep := httptest.NewRecorder()
		f.mux.ServeHTTP(rep, req)
		if rep.Code != want {
			t.Fatalf("worker %s: %d want %d: %s", payload["action"], rep.Code, want, rep.Body)
		}
		var body map[string]string
		if rep.Code == 200 {
			if e := json.Unmarshal(rep.Body.Bytes(), &body); e != nil {
				t.Fatal(e)
			}
		}
		return body
	}
	claim := map[string]string{"action": "claim"}
	call(claim, false, 409)
	lease := call(claim, true, 200)
	if lease["output_capability"] != ciWindowsOutput || lease["revision"] != tip.Latest || lease["pipeline_digest"] != fmt.Sprintf("%x", sha256.Sum256([]byte(plan))) {
		t.Fatal("unbound assignment")
	}
	upload := func(kind, body, revision, digest, token string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", CIWorkerPath+"/"+lease["id"]+"/output/"+kind, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+registration.Token)
		req.Header.Set(ciWindowsHeader, "1")
		req.Header.Set(ciWindowsOutputHeader, ciWindowsOutput)
		req.Header.Set(ciOutputLeaseHeader, token)
		req.Header.Set(ciRevisionHeader, revision)
		req.Header.Set(ciPlanHeader, digest)
		rep := httptest.NewRecorder()
		f.mux.ServeHTTP(rep, req)
		if rep.Code != want {
			t.Fatalf("upload %s: %d want %d: %s", kind, rep.Code, want, rep.Body)
		}
	}
	put := func(kind, body string, want int) {
		t.Helper()
		upload(kind, body, lease["revision"], lease["pipeline_digest"], lease["lease"], want)
	}
	finish := func(result string, want int) {
		t.Helper()
		call(map[string]string{"action": "finish", "id": lease["id"], "lease": lease["lease"], "result": result}, true, want)
	}
	download := func(kind, actor string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := request(t, f.mux, "GET", jobs+"/"+lease["id"]+"/output/"+kind, actor, nil)
		if w.Code != status {
			t.Fatalf("download %s: %d want %d: %s", kind, w.Code, status, w.Body)
		}
		return w
	}
	retry := func() {
		t.Helper()
		old := lease
		f.request(t, "POST", jobs+"/"+lease["id"]+"/retry", owner, nil, 204)
		lease = call(claim, true, 200)
		if old["id"] == lease["id"] || old["lease"] == lease["lease"] {
			t.Fatal("retry reused identity")
		}
		f.request(t, "GET", jobs+"/"+old["id"]+"/output/log", owner, nil, 404)
	}
	artifact := windowsReceiptArchive(t, "known-checksum-artifact")
	const log = "completed build\n"
	upload("artifact", artifact, strings.Repeat("e", 64), lease["pipeline_digest"], lease["lease"], 409)
	upload("artifact", artifact, lease["revision"], strings.Repeat("f", 64), lease["lease"], 409)
	upload("artifact", artifact, lease["revision"], lease["pipeline_digest"], uuid.NewString(), 409)
	put("log", strings.Repeat("x", int(ciOutputLimit("log"))+1), 413)
	put("log", "\x1b", 422)
	put("log", log, 204)
	put("artifact", "not an archive", 422)
	put("artifact", strings.Repeat("\x00", 1024), 422)
	finish("success", 409)
	f.exec(t, "INSERT INTO ci_job_outputs(job_id,kind,repository_id,lease,content,digest,expires_at,size_bytes) VALUES(?,?,?,?,?,?,?,?)", uuid.NewString(), "artifact", f.repoID, "other", []byte("fixture"), "digest", time.Now().Unix()+500, ciOutputRepositoryQuota)
	put("artifact", artifact, 413)
	f.exec(t, "DELETE FROM ci_job_outputs WHERE lease='other'")
	put("artifact", artifact, 204)
	put("artifact", artifact, 204)
	put("artifact", windowsReceiptArchive(t, "different bytes"), 409)
	download("artifact", owner, 404)
	finish("success", 204)
	finish("success", 204)
	for typ, data := range map[string]string{"log": log, "artifact": artifact} {
		w := download(typ, owner, 200)
		if w.Body.String() != data || w.Header().Get(ciRevisionHeader) != lease["revision"] || w.Header().Get(ciPlanHeader) != lease["pipeline_digest"] || w.Header().Get("X-SourceLab-CI-Content-SHA256") != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) {
			t.Fatalf("incorrect %s receipt/bytes", typ)
		}
		download(typ, f.seed.OutsiderID, 403)
	}
	f.exec(t, "UPDATE ci_job_outputs SET content=? WHERE job_id=? AND kind='artifact'", []byte("bad database contents"), lease["id"])
	download("artifact", owner, 503)
	retry()
	put("artifact", artifact, 204)
	put("log", log, 204)
	finish("failure", 204)
	finish("failure", 204)
	download("log", owner, 200)
	download("artifact", owner, 404)
	var remaining int64
	if err := f.orm.Model(&cijob.Output{}).Where("job_id=? AND kind='artifact'", lease["id"]).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatal("failed artifact was retained")
	}
	retry()
	put("log", log, 204)
	native.run(work, "--remote", "branch", "unprotect", tip.ID)
	put("artifact", artifact, 409)
	finish("failure", 409)
	finish("success", 409)
	download("log", owner, 404)
	finish("cancelled", 204)
	download("log", owner, 404)
	if err := f.orm.Model(&cijob.Output{}).Where("job_id=?", lease["id"]).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatal("cancelled output was retained")
	}
	native.run(work, "--remote", "branch", "protect", tip.ID)
	retry()
	put("artifact", artifact, 204)
	put("log", log, 204)
	f.exec(t, "UPDATE ci_job_outputs SET expires_at=? WHERE job_id=?", time.Now().Unix()-1, lease["id"])
	finish("success", 409)
}

func windowsReceiptArchive(t *testing.T, payload string) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "package.txt", Size: int64(len(payload)), Typeflag: tar.TypeReg, Mode: 0644, Format: tar.FormatUSTAR}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
