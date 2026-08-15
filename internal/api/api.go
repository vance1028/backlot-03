// Package api exposes the backlot use cases over HTTP.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"backlot/internal/boxoffice"
	"backlot/internal/construction"
	"backlot/internal/errs"
	"backlot/internal/exportx"
	"backlot/internal/model"
	"backlot/internal/pipeline"
	"backlot/internal/report"
	"backlot/internal/schedule"
	"backlot/internal/store"
)

// Deps are the services the HTTP layer talks to.
type Deps struct {
	Store        *store.Store
	Construction *construction.Service
	Schedule     *schedule.Service
	BoxOffice    *boxoffice.Service
	Report       *report.Service
	// Pipeline is the batch runner shared by the batch endpoint.
	Pipeline *pipeline.Runner
	Now      func() time.Time
	Logger   *log.Logger
}

// Server is the backlot HTTP handler.
type Server struct {
	deps Deps
	mux  *http.ServeMux
}

// NewServer wires the routes.
func NewServer(deps Deps) *Server {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	s := &Server{deps: deps, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler and turns panics into 500 responses.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			if s.deps.Logger != nil {
				s.deps.Logger.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "internal error"})
		}
	}()
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)

	s.mux.HandleFunc("GET /api/productions", s.listProductions)
	s.mux.HandleFunc("GET /api/zones", s.listZones)
	s.mux.HandleFunc("GET /api/zones/{id}/progress", s.zoneProgress)
	s.mux.HandleFunc("GET /api/zones/{id}/structures", s.listStructures)
	s.mux.HandleFunc("GET /api/zones/{id}/ready", s.readyStructures)
	s.mux.HandleFunc("POST /api/zones/{id}/structures", s.addStructure)
	s.mux.HandleFunc("GET /api/structures/{id}", s.getStructure)
	s.mux.HandleFunc("POST /api/structures/{id}/advance", s.advanceStructure)
	s.mux.HandleFunc("POST /api/structures/{id}/inspect", s.inspectStructure)

	s.mux.HandleFunc("GET /api/stages", s.listStages)
	s.mux.HandleFunc("GET /api/stages/{id}/bookings", s.listBookings)
	s.mux.HandleFunc("GET /api/stages/{id}/waitlist", s.listWaitlist)
	s.mux.HandleFunc("POST /api/bookings", s.book)
	s.mux.HandleFunc("POST /api/reservations", s.reserve)
	s.mux.HandleFunc("POST /api/reservations/bulk", s.reserveBulk)
	s.mux.HandleFunc("DELETE /api/bookings/{id}", s.cancelBooking)

	s.mux.HandleFunc("GET /api/shootdays", s.listShootDays)
	s.mux.HandleFunc("GET /api/shootdays/{id}", s.getShootDay)
	s.mux.HandleFunc("GET /api/shootdays/{id}/readiness", s.readiness)

	s.mux.HandleFunc("GET /api/boxoffice/{id}", s.boxOfficeSummary)
	s.mux.HandleFunc("GET /api/boxoffice/{id}/wall", s.releaseWall)

	s.mux.HandleFunc("GET /api/report/overview", s.overview)
	s.mux.HandleFunc("GET /api/report/stage-loads", s.stageLoads)

	s.mux.HandleFunc("POST /api/exports/structures", s.exportStructures)
	s.mux.HandleFunc("POST /api/exports/callsheet", s.exportCallSheet)
	s.mux.HandleFunc("POST /api/exports/running-totals", s.exportRunningTotals)

	s.mux.HandleFunc("POST /api/pipeline/run", s.runPipeline)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   s.deps.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) listProductions(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Store.ListProductions()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) listZones(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Store.ListZones()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) zoneProgress(w http.ResponseWriter, r *http.Request) {
	progress, err := s.deps.Construction.Progress(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, progress)
}

func (s *Server) listStructures(w http.ResponseWriter, r *http.Request) {
	zoneID := r.PathValue("id")
	if _, err := s.deps.Store.Zone(zoneID); err != nil {
		writeError(w, fmt.Errorf("zone %s: %w", zoneID, err))
		return
	}
	items := s.deps.Construction.List(zoneID)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) readyStructures(w http.ResponseWriter, r *http.Request) {
	items, err := s.deps.Construction.ReadyForShooting(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) addStructure(w http.ResponseWriter, r *http.Request) {
	var req construction.AddRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.ZoneID = r.PathValue("id")
	structure, err := s.deps.Construction.Add(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, structure)
}

func (s *Server) getStructure(w http.ResponseWriter, r *http.Request) {
	structure, err := s.deps.Construction.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, structure)
}

func (s *Server) advanceStructure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	structure, err := s.deps.Construction.Advance(r.PathValue("id"), model.BuildStatus(req.Status))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, structure)
}

func (s *Server) inspectStructure(w http.ResponseWriter, r *http.Request) {
	var req construction.InspectRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	structure, err := s.deps.Construction.Inspect(r.PathValue("id"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, structure)
}

func (s *Server) listStages(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Store.ListStages()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) listBookings(w http.ResponseWriter, r *http.Request) {
	items := s.deps.Schedule.Bookings(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) listWaitlist(w http.ResponseWriter, r *http.Request) {
	items := s.deps.Schedule.Waitlist(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	var req schedule.BookRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	booking, err := s.deps.Schedule.Book(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, booking)
}

func (s *Server) reserve(w http.ResponseWriter, r *http.Request) {
	var req schedule.BookRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	reservation, err := s.deps.Schedule.Reserve(req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if reservation.Outcome == schedule.OutcomeWaitlisted {
		status = http.StatusAccepted
	}
	writeJSON(w, status, reservation)
}

func (s *Server) reserveBulk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Requests []schedule.BookRequest `json:"requests"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.deps.Schedule.ReserveBulk(req.Requests))
}

func (s *Server) cancelBooking(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Schedule.Cancel(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"cancelled": r.PathValue("id")})
}

func (s *Server) listShootDays(w http.ResponseWriter, r *http.Request) {
	items := s.deps.Store.ListShootDays(r.URL.Query().Get("production_id"))
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) getShootDay(w http.ResponseWriter, r *http.Request) {
	day, err := s.deps.Store.ShootDay(r.PathValue("id"))
	if err != nil {
		writeError(w, fmt.Errorf("shoot day %s: %w", r.PathValue("id"), err))
		return
	}
	writeJSON(w, http.StatusOK, day)
}

func (s *Server) readiness(w http.ResponseWriter, r *http.Request) {
	readiness, err := s.deps.Report.Readiness(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, readiness)
}

func (s *Server) boxOfficeSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.deps.BoxOffice.Summarize(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) releaseWall(w http.ResponseWriter, r *http.Request) {
	wall, err := s.deps.Report.Wall(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wall)
}

func (s *Server) overview(w http.ResponseWriter, _ *http.Request) {
	overview, err := s.deps.Report.Overview()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) stageLoads(w http.ResponseWriter, _ *http.Request) {
	loads := s.deps.Report.StageLoads()
	writeJSON(w, http.StatusOK, map[string]any{"items": loads, "count": len(loads)})
}

// exportRequest is the payload shared by the export endpoints.
type exportRequest struct {
	Target string `json:"target"`
	Format string `json:"format"`
	Path   string `json:"path"`
}

func (s *Server) exportStructures(w http.ResponseWriter, r *http.Request) {
	req, format, ok := s.decodeExport(w, r)
	if !ok {
		return
	}
	if err := s.deps.Report.ExportStructures(req.Target, format, req.Path); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"written": req.Path})
}

func (s *Server) exportCallSheet(w http.ResponseWriter, r *http.Request) {
	req, format, ok := s.decodeExport(w, r)
	if !ok {
		return
	}
	if err := s.deps.Report.ExportCallSheet(req.Target, format, req.Path); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"written": req.Path})
}

func (s *Server) exportRunningTotals(w http.ResponseWriter, r *http.Request) {
	req, format, ok := s.decodeExport(w, r)
	if !ok {
		return
	}
	if err := s.deps.Report.ExportRunningTotals(req.Target, format, req.Path); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"written": req.Path})
}

func (s *Server) decodeExport(w http.ResponseWriter, r *http.Request) (exportRequest, exportx.Format, bool) {
	var req exportRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return req, "", false
	}
	if req.Target == "" || req.Path == "" {
		writeError(w, fmt.Errorf("export: target and path are required: %w", errs.ErrInvalid))
		return req, "", false
	}
	if req.Format == "" {
		req.Format = string(exportx.FormatCSV)
	}
	format, err := exportx.ParseFormat(req.Format)
	if err != nil {
		writeError(w, err)
		return req, "", false
	}
	return req, format, true
}

func (s *Server) runPipeline(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind      string   `json:"kind"`
		Targets   []string `json:"targets"`
		TimeoutMS int      `json:"timeout_ms"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Kind == "" {
		writeError(w, fmt.Errorf("run pipeline: kind is required: %w", errs.ErrInvalid))
		return
	}
	if s.deps.Pipeline == nil {
		writeError(w, fmt.Errorf("run pipeline: no runner configured: %w", errs.ErrInvalid))
		return
	}

	ctx := r.Context()
	if req.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	summary, err := s.deps.Pipeline.Run(ctx, pipeline.PlanJobs(req.Kind, req.Targets))
	status := http.StatusOK
	payload := map[string]any{"summary": summary}
	if err != nil {
		status = http.StatusAccepted
		payload["detail"] = err.Error()
	}
	writeJSON(w, status, payload)
}

func decode(r *http.Request, target any) error {
	if r.Body == nil {
		return fmt.Errorf("decode body: empty body: %w", errs.ErrInvalid)
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("decode body: %v: %w", err, errs.ErrInvalid)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, StatusFor(err), map[string]string{"detail": err.Error()})
}

// StatusFor maps a service error onto an HTTP status code.
func StatusFor(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, errs.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, errs.ErrNotReady):
		return http.StatusUnprocessableEntity
	case errors.Is(err, errs.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, errs.ErrConflict), errors.Is(err, errs.ErrIllegalTransition):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}
