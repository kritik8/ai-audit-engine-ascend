package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/user/ai-audit-engine/go-engine/engine"
)

var (
	port    = flag.String("port", "8080", "Port to run Go engine on")
	dataDir = flag.String("data-dir", "data", "Directory to persist data files")
)

type RollbackRequest struct {
	Version int `json:"version"`
}

func main() {
	flag.Parse()

	// Resolve absolute path for dataDir
	absDataDir, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("Failed to resolve absolute path for data dir: %v", err)
	}

	log.Printf("Initializing store in: %s", absDataDir)
	store, err := engine.NewStore(absDataDir)
	if err != nil {
		log.Fatalf("Failed to initialize store: %v", err)
	}

	reconciler := engine.NewReconciler(store)

	mux := http.NewServeMux()

	// POST /events
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var ev engine.Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			http.Error(w, "Invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		state, err := reconciler.IngestEvent(ev)
		if err != nil {
			if strings.Contains(err.Error(), "duplicate event ID") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(state)
	})

	// POST /replay
	mux.HandleFunc("/replay", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var ev engine.Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			http.Error(w, "Invalid JSON payload: "+err.Error(), http.StatusBadRequest)
			return
		}

		state, err := reconciler.ReplayEvent(ev)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(state)
	})

	// GET /cases
	mux.HandleFunc("/cases", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cases := store.ListCases()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(cases)
	})

	// GET /cases/{case_id}
	// GET /cases/{case_id}/versions
	// GET /cases/{case_id}/versions/{version_id}
	// POST /cases/{case_id}/rollback
	mux.HandleFunc("/cases/", func(w http.ResponseWriter, r *http.Request) {
		pathParts := strings.Split(strings.TrimPrefix(r.URL.Path, "/cases/"), "/")
		if len(pathParts) == 0 || pathParts[0] == "" {
			http.Error(w, "Missing case ID", http.StatusBadRequest)
			return
		}
		caseID := pathParts[0]

		if len(pathParts) == 1 {
			// GET /cases/{case_id}
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			state, err := store.GetState(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			trail, err := store.GetAuditTrail(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			res := map[string]interface{}{
				"state":       state,
				"audit_trail": trail,
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(res)
			return
		}

		if pathParts[1] == "versions" {
			if len(pathParts) == 2 {
				// GET /cases/{case_id}/versions
				if r.Method != http.MethodGet {
					http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
					return
				}
				versions, err := store.GetStateVersions(caseID)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(versions)
				return
			}

			// GET /cases/{case_id}/versions/{version_id}
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			vID, err := strconv.Atoi(pathParts[2])
			if err != nil {
				http.Error(w, "Invalid version ID", http.StatusBadRequest)
				return
			}
			versionState, err := store.GetStateVersion(caseID, vID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(versionState)
			return
		}

		if pathParts[1] == "rollback" {
			// POST /cases/{case_id}/rollback
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			var rbReq RollbackRequest
			if err := json.NewDecoder(r.Body).Decode(&rbReq); err != nil {
				http.Error(w, "Invalid rollback payload", http.StatusBadRequest)
				return
			}

			log.Printf("Rolling back case %s to version %d", caseID, rbReq.Version)
			err := store.RollbackState(caseID, rbReq.Version, func(cID string) error {
				return reconciler.Reconcile(cID, "rollback")
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}

			// Return the new current state
			state, err := store.GetState(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(state)
			return
		}

		if pathParts[1] == "replay" {
			// POST /cases/{case_id}/replay
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			log.Printf("Replaying all events for case %s", caseID)
			err := reconciler.Reconcile(caseID, "replay")
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			state, err := store.GetState(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(state)
			return
		}

		if pathParts[1] == "events" {
			// GET /cases/{case_id}/events
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			evs, err := store.GetEvents(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(evs)
			return
		}

		if pathParts[1] == "conflicts" {
			// GET /cases/{case_id}/conflicts
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			conflicts, err := reconciler.GetConflicts(caseID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(conflicts)
			return
		}

		http.NotFound(w, r)
	})

	server := &http.Server{
		Addr:         ":" + *port,
		Handler:      loggingMiddleware(mux),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	log.Printf("Go Engine HTTP Server listening on port %s", *port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server failed: %v", err)
	}
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		log.Printf("Started %s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
		log.Printf("Completed %s %s in %v", r.Method, r.URL.Path, time.Since(start))
	})
}
