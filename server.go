package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/naps-apprentice-stipend-reimbursement/internal/naps"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. The clock
// is injected so tests can fix "today"; it is read at every request, never
// cached, so a page left open overnight still works from the right date.
type Server struct {
	store *Store
	ui    fs.FS
	clock func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS, clock func() time.Time) *Server {
	s := &Server{store: store, ui: ui, clock: clock, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/claim", s.handleClaim)
	s.mux.HandleFunc("GET /api/claim.csv", s.handlePacket)
	s.mux.HandleFunc("GET /api/assess", s.handleAssess)
	s.mux.HandleFunc("GET /api/log", s.handleLog)
	s.mux.HandleFunc("POST /api/contract", s.handleContract)
	s.mux.HandleFunc("POST /api/month", s.handleMonth)
	s.mux.HandleFunc("POST /api/params", s.handleParams)
	s.mux.HandleFunc("POST /api/confirm", s.handleConfirm)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

// now is the machine clock; today is the machine's calendar date as a UTC
// midnight, the form every date in the register takes.
func (s *Server) now() (time.Time, time.Time) {
	t := s.clock()
	return t, time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

type sourceInfo struct {
	Rates, Increase, GovShare, SchemeEnd, PayBy, Window string
}

type contractView struct {
	naps.ContractState
	CategoryLabel string             `json:"categoryLabel"`
	Timeline      []naps.MonthStatus `json:"timeline"`
	LookAlikes    []string           `json:"lookAlikes"`
}

type stateResponse struct {
	Today        string              `json:"today"`
	ThisMonth    string              `json:"thisMonth"`
	LastMonth    string              `json:"lastMonth"`
	DataFile     string              `json:"dataFile"`
	Broken       string              `json:"broken"`
	Params       naps.Params         `json:"params"`
	Defaults     naps.Params         `json:"defaults"`
	Fingerprint  string              `json:"fingerprint"`
	Confirmed    bool                `json:"confirmed"`
	ConfirmedBy  string              `json:"confirmedBy"`
	ConfirmSeq   int                 `json:"confirmSeq"`
	Sources      sourceInfo          `json:"sources"`
	Categories   []naps.CategoryInfo `json:"categories"`
	Contracts    []contractView      `json:"contracts"`
	Entries      int                 `json:"entries"`
	PacketNotice string              `json:"packetNotice"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	_, today := s.now()
	out := stateResponse{
		Today: naps.Day(today), ThisMonth: naps.MonthKey(today), LastMonth: naps.MonthKey(today.AddDate(0, 0, -today.Day())),
		DataFile: s.store.Path(), Broken: s.store.Broken(), Defaults: naps.DefaultParams(),
		Sources:    sourceInfo{naps.SourceRates, naps.SourceIncrease, naps.SourceGovShare, naps.SourceSchemeEnd, naps.SourcePayBy, naps.SourceWindow},
		Categories: naps.Categories, Contracts: []contractView{}, PacketNotice: naps.PacketNotice,
	}
	s.store.Read(func(reg *naps.Register) {
		out.Params = reg.Params()
		out.Fingerprint = out.Params.Fingerprint()
		ok, c, seq := reg.Confirmed()
		out.Confirmed, out.ConfirmSeq = ok, seq
		if c != nil {
			out.ConfirmedBy = c.By
		}
		alike := reg.LookAlikes()
		for _, cs := range reg.Contracts() {
			tl, _ := reg.Timeline(cs.Root, today)
			view := contractView{ContractState: cs, CategoryLabel: naps.CategoryLabel(cs.Contract.Category), Timeline: tl, LookAlikes: alike[cs.Root]}
			if view.LookAlikes == nil {
				view.LookAlikes = []string{}
			}
			out.Contracts = append(out.Contracts, view)
		}
		out.Entries = len(reg.Log.Entries)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) claim(r *http.Request) (naps.ClaimMonth, error) {
	_, today := s.now()
	var out naps.ClaimMonth
	var err error
	s.store.Read(func(reg *naps.Register) { out, err = reg.Claim(r.URL.Query().Get("month"), today) })
	return out, err
}

func (s *Server) handleClaim(w http.ResponseWriter, r *http.Request) {
	out, err := s.claim(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePacket(w http.ResponseWriter, r *http.Request) {
	out, err := s.claim(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+naps.PacketFilename(out)+`"`)
	_ = naps.WritePacket(w, out) // an export touches nothing; a cut-off download is simply taken again
}

func (s *Server) handleAssess(w http.ResponseWriter, r *http.Request) {
	_, today := s.now()
	root, err := strconv.Atoi(r.URL.Query().Get("contract"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not an apprentice", r.URL.Query().Get("contract")))
		return
	}
	var out naps.Assessment
	month := r.URL.Query().Get("month")
	leave, leaveErr := strconv.Atoi(r.URL.Query().Get("leave"))
	s.store.Read(func(reg *naps.Register) {
		if leaveErr == nil {
			out, err = reg.Preview(root, month, leave, today)
			return
		}
		out, err = reg.Assess(root, month, today)
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type logResponse struct {
	Entries  []naps.Entry `json:"entries"`
	BreaksAt int          `json:"breaksAt"` // -1 when every entry verifies
	Why      string       `json:"why"`
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	var out logResponse
	s.store.Read(func(reg *naps.Register) {
		out.Entries = append([]naps.Entry{}, reg.Log.Entries...)
		out.BreaksAt, out.Why = reg.Log.Verify()
	})
	writeJSON(w, http.StatusOK, out)
}

type contractRequest struct {
	Supersedes int           `json:"supersedes"`
	Reason     string        `json:"reason"`
	Contract   naps.Contract `json:"contract"`
}

func (s *Server) handleContract(w http.ResponseWriter, r *http.Request) {
	var in contractRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, _ := s.now()
	var saved naps.Entry
	err := s.store.Write(func(reg *naps.Register) error {
		var err error
		if in.Supersedes == 0 {
			saved, err = reg.AddContract(in.Contract, now)
		} else {
			saved, err = reg.CorrectContract(in.Supersedes, in.Contract, in.Reason, now)
		}
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type monthRequest struct {
	Supersedes int              `json:"supersedes"`
	Reason     string           `json:"reason"`
	Record     naps.MonthRecord `json:"record"`
}

func (s *Server) handleMonth(w http.ResponseWriter, r *http.Request) {
	var in monthRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, today := s.now()
	var saved naps.Entry
	err := s.store.Write(func(reg *naps.Register) error {
		var err error
		if in.Supersedes == 0 {
			saved, err = reg.RecordMonth(in.Record, now, today)
		} else {
			saved, err = reg.CorrectMonth(in.Supersedes, in.Record, in.Reason, now, today)
		}
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type paramsRequest struct {
	Reason string      `json:"reason"`
	Params naps.Params `json:"params"`
}

type paramsResponse struct {
	Entry    naps.Entry `json:"entry"`
	Affected []string   `json:"affected"`
}

func (s *Server) handleParams(w http.ResponseWriter, r *http.Request) {
	var in paramsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, _ := s.now()
	out := paramsResponse{Affected: []string{}}
	err := s.store.Write(func(reg *naps.Register) error {
		e, affected, err := reg.SetParams(in.Params, in.Reason, now)
		out.Entry = e
		out.Affected = append(out.Affected, affected...)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type confirmRequest struct {
	By          string `json:"by"`
	Fingerprint string `json:"fingerprint"` // the figures the operator was looking at
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var in confirmRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, _ := s.now()
	var saved naps.Entry
	err := s.store.Write(func(reg *naps.Register) error {
		if in.Fingerprint != reg.Params().Fingerprint() {
			return fmt.Errorf("the figures changed since this page loaded; reload and check them again")
		}
		var err error
		saved, err = reg.Confirm(in.By, now)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %s", strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
