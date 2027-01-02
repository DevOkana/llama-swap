package server

import (
	"errors"
	"net/http"

	"github.com/mostlygeek/llama-swap/internal/router"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

func (s *Server) savedContextsRouter(w http.ResponseWriter) (router.SavedContextsRouter, bool) {
	control, ok := s.local.(router.SavedContextsRouter)
	if !ok {
		http.Error(w, "saved contexts are not available", http.StatusNotFound)
	}
	return control, ok
}

func (s *Server) handleAPISavedContexts(w http.ResponseWriter, r *http.Request) {
	control, ok := s.savedContextsRouter(w)
	if !ok {
		return
	}
	model := r.URL.Query().Get("model")
	if model == "" {
		http.Error(w, "model is required", http.StatusBadRequest)
		return
	}
	status, err := control.SavedContexts(r.Context(), model)
	if err != nil {
		http.Error(w, err.Error(), savedContextsHTTPStatus(err))
		return
	}
	writeManualJSON(w, http.StatusOK, status)
}

func (s *Server) handleAPIDeleteSavedContexts(w http.ResponseWriter, r *http.Request) {
	control, ok := s.savedContextsRouter(w)
	if !ok {
		return
	}
	var body struct {
		Model        string `json:"model"`
		Conversation string `json:"conversation"`
		All          bool   `json:"all"`
	}
	if err := decodeManualPlacementBody(w, r, &body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if body.Model == "" || body.All == (body.Conversation != "") {
		http.Error(w, "model and either conversation or all=true are required", http.StatusBadRequest)
		return
	}
	var err error
	if body.All {
		err = control.DeleteSavedContexts(r.Context(), body.Model)
	} else {
		err = control.DeleteSavedContext(r.Context(), body.Model, body.Conversation)
	}
	if err != nil {
		http.Error(w, err.Error(), savedContextsHTTPStatus(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func savedContextsHTTPStatus(err error) int {
	if errors.Is(err, scheduler.ErrContextsNotSaved) || errors.Is(err, router.ErrSavedContextNotFound) {
		return http.StatusNotFound
	}
	return placementHTTPStatus(err)
}
