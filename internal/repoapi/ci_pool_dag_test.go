package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/google/uuid"
)

func TestCIPoolDAGHTTPRunsIndependentJobsAndFencesLeases(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.ciVariableVault = civariable.NewVault([]byte("disposable-output-test-material"))
	f.s.registerCIVariables(f.mux)
	f.s.issueRunnerCheckoutToken = func(ctx context.Context, lease string) (string, error) {
		if _, found, err := f.s.FindRunnerCheckout(ctx, lease); err != nil || !found {
			return "", errors.New("no active checkout lease")
		}
		return strings.Repeat("x", 48), nil
	}
	f.mux.HandleFunc("POST "+CIPoolWorkerPath, f.s.dispatchCIPoolWorker)
	f.mux.HandleFunc("PUT "+CIPoolWorkerPath+"/{job_id}/output/{kind}", f.s.ciUploadDAGOutput)
	f.mux.HandleFunc("GET /api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs/{job_name}/output/{kind}", f.s.ciReadDAGOutput)
	f.mux.HandleFunc("GET /api/v1/repos/{repo_id}/ci-pipeline-history", f.s.listCIPoolRunHistory)
	f.mux.HandleFunc("GET /api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs", f.s.listCIPoolDAGJobs)
	f.mux.HandleFunc("POST /api/v1/repos/{repo_id}/ci-pipelines/{run_id}/cancel", f.s.cancelCIPoolRun)
	register := func(repo string) string {
		t.Helper()
		var response struct{ Token string }
		body := f.request(t, "POST", "/api/v1/repos/"+repo+"/ci-shared-runners", f.seed.OwnerID, ciSharedRunnerInput{
			Name: "CI worker", ExpiresInDays: 1, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true,
		}, 201)
		if err := json.Unmarshal([]byte(body), &response); err != nil || response.Token == "" {
			t.Fatalf("worker token response: %v", err)
		}
		return response.Token
	}
	first, second, outsider := register(f.repoID), register(f.repoID), register(f.siblingID)
	pin, digest := strings.Repeat("b", 64), strings.Repeat("c", 64)
	graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, f.nativeID, f.nativeID, pin, digest, []cijob.DAGJobSpec{
		{Name: "Lint"}, {Name: "Build"}, {Name: "Integration", Stage: 1, Needs: []string{"Build"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	parent := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID,
		Branch: f.nativeID, Revision: pin, State: "queued", Created: time.Now().Unix(), Executor: "docker", DAGRole: ciDAGRoot}
	if err := f.orm.Create(&graph).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.orm.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	type assignment struct {
		ID               string `json:"id"`
		Lease            string `json:"lease"`
		Revision         string `json:"revision"`
		Protocol         string `json:"pipeline_protocol"`
		OutputCapability string `json:"output_capability"`
		Job              string `json:"pipeline_job"`
		Digest           string `json:"pipeline_digest"`
		Token            string `json:"lore_token"`
	}
	send := func(token string, input map[string]string, want int) assignment {
		t.Helper()
		raw, _ := json.Marshal(input)
		req := httptest.NewRequest("POST", CIPoolWorkerPath, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		f.mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s: HTTP %d want %d: %s", input["action"], res.Code, want, res.Body)
		}
		var response assignment
		if want == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
		}
		return response
	}
	claim := func(token string, want int) assignment {
		t.Helper()
		return send(token, map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": ciDAGProtocol, "pipeline_output": ciDAGOutputCapability}, want)
	}
	action := func(token, verb string, item assignment, result string, want int) assignment {
		t.Helper()
		return send(token, map[string]string{"action": verb, "id": item.ID, "lease": item.Lease, "result": result}, want)
	}
	send(first, map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}, 204)
	claim(outsider, 204)
	lint, build := claim(first, 200), claim(second, 200)
	outpath := "/api/v1/repos/" + f.repoID + "/ci-pipelines/" + parent.ID + "/jobs/"
	upload := func(token string, job assignment, kind, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", CIPoolWorkerPath+"/"+job.ID+"/output/"+kind, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(ciOutputLeaseHeader, job.Lease)
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("upload %s got HTTP %d want %d: %s", kind, rec.Code, want, rec.Body)
		}
	}
	upload(second, lint, "log", "wrong worker", 409)
	upload(first, lint, "log", strings.Repeat("z", (64<<10)+1), 413)
	upload(first, lint, "log", "safe logged output\x00\n", 204)
	upload(first, lint, "log", "safe logged output\x00\n", 204)
	upload(first, lint, "log", "different log", 409)
	upload(first, lint, "artifact", "opaque artifact bytes", 204)
	f.request(t, "GET", outpath+"Lint/output/log", f.seed.OwnerID, nil, 404)
	for i, item := range []assignment{lint, build} {
		want := []string{"Lint", "Build"}[i]
		if item.Job != want || item.Protocol != ciDAGProtocol || item.OutputCapability != ciDAGOutputCapability || item.Revision != pin || item.Digest != digest || item.Token != "" || item.ID == parent.ID {
			t.Fatalf("wrong isolated assignment: %+v", item)
		}
	}
	if lint.ID == build.ID || lint.Lease == build.Lease {
		t.Fatal("workers share a lease")
	}
	claim(second, 204)
	action(second, "checkout", lint, "", 409)
	checkout := action(first, "checkout", lint, "", 200)
	if checkout.Job != lint.Job || checkout.Digest != digest || checkout.Token == "" {
		t.Fatalf("bad checkout metadata: %+v", checkout)
	}
	action(first, "heartbeat", lint, "", 204)
	action(first, "finish", lint, "success", 204)
	if got := f.request(t, "GET", outpath+"Lint/output/log", f.seed.OwnerID, nil, 200); got != "safe logged output\n" {
		t.Fatalf("unexpected log output: %q", got)
	}
	f.request(t, "GET", outpath+"Lint/output/log", f.seed.OutsiderID, nil, 403)
	artifact := request(t, f.mux, "GET", outpath+"Lint/output/artifact", f.seed.OwnerID, nil)
	if artifact.Code != 200 || artifact.Body.String() != "opaque artifact bytes" || !strings.HasPrefix(artifact.Header().Get("Content-Disposition"), "attachment;") ||
		artifact.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("managed artifacts must stay opaque quarantined downloads")
	}
	upload(first, lint, "log", "stale output", 409)
	claim(first, 204)
	action(second, "finish", build, "success", 204)
	action(second, "finish", build, "success", 204)
	deploy := claim(first, 200)
	if deploy.Job != "Integration" {
		t.Fatal("dependent stage not released")
	}
	history := f.request(t, "GET", "/api/v1/repos/"+f.repoID+"/ci-pipeline-history", f.seed.OwnerID, nil, 200)
	if !strings.Contains(history, parent.ID) || strings.Contains(history, lint.ID) || strings.Contains(history, deploy.Lease) {
		t.Fatalf("child leaked into history: %s", history)
	}
	jobPath := "/api/v1/repos/" + f.repoID + "/ci-pipelines/" + parent.ID + "/jobs"
	view := f.request(t, "GET", jobPath, f.seed.OwnerID, nil, 200)
	for _, secret := range []string{lint.Lease, build.Lease, deploy.Lease, digest, lint.ID, build.ID, deploy.ID} {
		if strings.Contains(view, secret) {
			t.Fatal("job status leaked internal lease, digest, or attempt id")
		}
	}
	if !strings.Contains(view, `"log_available":true,"artifact_available":true`) || !strings.Contains(view, `"name":"Integration","stage":1,"needs":["Build"],"state":"running"`) {
		t.Fatalf("wrong logical job state: %s", view)
	}
	f.request(t, "GET", jobPath, f.seed.OutsiderID, nil, 403)
	f.request(t, "GET", "/api/v1/repos/"+f.siblingID+"/ci-pipelines/"+parent.ID+"/jobs", f.seed.OwnerID, nil, 404)
	varPath := "/api/v1/repos/" + f.repoID + "/ci-variables/OUTPUT_RESTRICTION_FIXTURE"
	f.request(t, "PUT", varPath, f.seed.OwnerID, map[string]any{
		"visibility": "masked_and_hidden", "kind": "variable", "protected": true, "expand": false, "value": "disposable-output-variable",
	}, 200)
	upload(first, deploy, "log", "with injected variables", 409)
	action(first, "checkout", deploy, "", 409)
	f.request(t, "DELETE", varPath, f.seed.OwnerID, nil, 204)
	upload(first, deploy, "log", "cancelled log", 204)
	cancel := f.request(t, "POST", "/api/v1/repos/"+f.repoID+"/ci-pipelines/"+parent.ID+"/cancel", f.seed.OwnerID, nil, 200)
	if !strings.Contains(cancel, `"state":"cancelled"`) {
		t.Fatal("incorrect cancellation view")
	}
	action(first, "checkout", deploy, "", 409)
	action(first, "heartbeat", deploy, "", 409)
	action(first, "finish", deploy, "success", 409)
	f.request(t, "GET", outpath+"Integration/output/log", f.seed.OwnerID, nil, 404)
	claim(second, 204)
	if _, found, err := f.s.FindRunnerCheckout(t.Context(), deploy.Lease); err != nil || found {
		t.Fatalf("cancelled lease still authorizes native read: %v", err)
	}
}
