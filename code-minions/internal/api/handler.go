package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/sumittiware/code-minions/internal/agentlog"
	"github.com/sumittiware/code-minions/internal/orchestrator"
	"github.com/sumittiware/code-minions/internal/storage"
)

const defaultListLimit = 50

type Handler struct {
	orchestrator *orchestrator.Orchestrator
}

func New(o *orchestrator.Orchestrator) *Handler {
	return &Handler{orchestrator: o}
}

func (h *Handler) Routes() http.Handler {
	r := chi.NewRouter()

	r.Get("/healthz", h.health)

	r.Post("/tasks", h.createTask)
	r.Get("/tasks", h.listTasks)
	r.Get("/tasks/{id}", h.getTask)
	r.Get("/tasks/{id}/logs", h.getTaskLogs)

	return r
}

type createTaskRequest struct {
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	Request string `json:"request"`
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	task, err := h.orchestrator.CreateTask(
		r.Context(), req.Repo, req.Branch, req.Request,
	)
	if err != nil {
		// A rejected repository or malformed request is the caller's error; a
		// queue failure is ours.
		if errors.Is(err, orchestrator.ErrRepoNotAllowed) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}

		log.Printf("createTask failed: %v", err)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	log.Printf("task created id=%s repo=%s", task.ID, task.Repo)
	writeJSON(w, http.StatusAccepted, task)
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	task, err := h.orchestrator.GetTask(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}

		log.Printf("getTask %s failed: %v", id, err)
		writeError(w, http.StatusInternalServerError, "could not load task")
		return
	}

	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	limit := defaultListLimit

	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	tasks, err := h.orchestrator.ListTasks(r.Context(), limit)
	if err != nil {
		log.Printf("listTasks failed: %v", err)
		writeError(w, http.StatusInternalServerError, "could not list tasks")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

// getTaskLogs returns the agent's own record of a run: the nodes it entered, the
// patches it produced, and the test results it saw.
//
// This is the minimum a reviewer needs to judge an agent-authored pull request
// without re-deriving what happened from the diff alone.
func (h *Handler) getTaskLogs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	task, err := h.orchestrator.GetTask(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}

		log.Printf("getTaskLogs %s failed: %v", id, err)
		writeError(w, http.StatusInternalServerError, "could not load task")
		return
	}

	if task.WorkspacePath == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"task_id": id,
			"note":    "no workspace recorded yet",
		})
		return
	}

	logs, err := agentlog.Read(task.WorkspacePath)
	if err != nil {
		log.Printf("getTaskLogs %s: read failed: %v", id, err)
		writeError(w, http.StatusInternalServerError, "could not read logs")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": id,
		"logs":    logs,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("write response failed: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
