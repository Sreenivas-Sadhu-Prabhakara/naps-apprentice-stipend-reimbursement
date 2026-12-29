package main

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var fixed = func() time.Time { return time.Date(2026, 12, 29, 9, 0, 0, 0, time.Local) }

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, fs.FS(fstest.MapFS{"index.html": {Data: []byte("ok")}}), fixed)
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

const contractBody = `{"contract":{"apprenticeId":"A-0001","name":"Asha Rao","contractNo":"C-1","registeredOn":"2025-10-01","trade":"Fitter","tradeCode":"","category":"school-10","start":"2025-10-01","end":"2026-09-30","sanctionedMonths":12,"scheme":"naps","firstTraining":true,"dbtReady":true,"note":""}}`

const monthBody = `{"record":{"contract":1,"month":"2026-01","unauthorisedLeave":0,"attendanceRef":"file 3","paid":"6,700","paidOn":"2026-02-05","mode":"bank","paymentRef":"UTR1","proofRef":"statement Feb"}}`

func TestRecordSurvivesRestartAndPacket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	if code, out, _ := call(t, s, "POST", "/api/contract", contractBody); code != 200 {
		t.Fatalf("contract: %d %v", code, out)
	}
	if code, out, _ := call(t, s, "POST", "/api/month", monthBody); code != 200 {
		t.Fatalf("month: %d %v", code, out)
	}
	s = newTestServer(t, path) // restart
	code, out, _ := call(t, s, "GET", "/api/claim?month=2026-01", "")
	if code != 200 || out["ready"].(float64) != 1 || out["govExpected"] != "1500.00" || out["draft"] != true {
		t.Fatalf("claim after restart: %d %v", code, out)
	}
	req := httptest.NewRequest("GET", "/api/claim.csv?month=2026-01", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	disp := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disp, "naps-claim-2026-01-DRAFT.csv") || strings.Contains(disp, "A-0001") || strings.Contains(disp, "Asha") {
		t.Fatalf("filename %q", disp)
	}
	if !strings.Contains(rec.Body.String(), "ready,,A-0001,Asha Rao,C-1") {
		t.Fatalf("packet:\n%s", rec.Body.String())
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
}

func TestBadInputIsRefusedLoudly(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	call(t, s, "POST", "/api/contract", contractBody)
	for _, body := range []string{
		strings.Replace(monthBody, `"6,700"`, `"67,00"`, 1),
		strings.Replace(monthBody, `"6,700"`, `6700`, 1),
		strings.Replace(monthBody, `"mode":"bank"`, `"mode":"bank","extra":1`, 1),
		strings.Replace(monthBody, `"2026-02-05"`, `"2026-12-30"`, 1),
	} {
		if code, out, _ := call(t, s, "POST", "/api/month", body); code != 400 || out["error"] == nil {
			t.Errorf("accepted %s: %d %v", body, code, out)
		}
	}
	if code, _, _ := call(t, s, "GET", "/api/claim?month=2026-13", ""); code != 400 {
		t.Error("a bad month was accepted")
	}
	if code, _, _ := call(t, s, "POST", "/api/confirm", `{"by":"me","fingerprint":"stale"}`); code != 400 {
		t.Error("a confirmation of figures the operator did not see was accepted")
	}
}

func TestDamagedFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"entries":[{"seq":1`, "other.json": `{"permits":[]}`} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened", name)
		}
	}
}

func TestTamperedFileOpensReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	call(t, s, "POST", "/api/contract", contractBody)
	call(t, s, "POST", "/api/month", monthBody)
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(raw), `6700.00`, `9700.00`, 1)), 0o600)
	s = newTestServer(t, path)
	_, state, _ := call(t, s, "GET", "/api/state", "")
	if !strings.Contains(state["broken"].(string), "entry 2") {
		t.Fatalf("broken = %v", state["broken"])
	}
	if code, _, _ := call(t, s, "POST", "/api/contract", strings.Replace(contractBody, "A-0001", "B-2", 1)); code != 400 {
		t.Fatal("a write was accepted on a broken chain")
	}
	_, lg, _ := call(t, s, "GET", "/api/log", "")
	if lg["breaksAt"].(float64) != 1 {
		t.Fatalf("log breaksAt %v", lg["breaksAt"])
	}
}

// Review: a month past the confirmed scheme end must show, before it is paid,
// the full stipend owed if NAPS support has lapsed, not only the reduced share.
func TestPreviewPastSchemeEndShowsTheFullStipend(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	body := strings.Replace(contractBody, `"end":"2026-09-30"`, `"end":"2026-12-31"`, 1)
	body = strings.Replace(body, `"sanctionedMonths":12`, `"sanctionedMonths":15`, 1)
	if code, out, _ := call(t, s, "POST", "/api/contract", body); code != 200 {
		t.Fatalf("contract: %d %v", code, out)
	}
	code, out, _ := call(t, s, "GET", "/api/assess?contract=1&month=2026-10&leave=0", "")
	if code != 200 || out["govStatus"] != "not-confirmed" || out["fullDue"] != "9020.00" || out["establishmentDue"] != "7520.00" {
		t.Fatalf("assess: %d %v", code, out)
	}
	js, err := fs.ReadFile(webFiles, "web/assets/app.js")
	if err != nil || !strings.Contains(string(js), `a.govStatus === "not-confirmed"`) || !strings.Contains(string(js), "owes the full") {
		t.Fatal("the Record preview no longer warns that the full stipend may be owed")
	}
}
