package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const maxBodyBytes = 1 << 20

type setRequest struct {
	Key        string `json:"key"`
	Value      string `json:"value"`
	TTLSeconds int    `json:"ttl_seconds"`
}

type response struct {
	Success bool    `json:"success"`
	Message string  `json:"message,omitempty"`
	Key     string  `json:"key,omitempty"`
	Value   *string `json:"value,omitempty"`
}

type server struct {
	cache *LRUCache
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", s.handleWelcome)
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /cache", s.handleCreate)
	mux.HandleFunc("GET /cache/{key}", s.handleGet)
	mux.HandleFunc("PUT /cache/{key}", s.handleUpdate)
	mux.HandleFunc("DELETE /cache/{key}", s.handleDelete)

	return logRequests(mux)
}

func (s *server) handleWelcome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeJSON(w, http.StatusNotFound, response{Message: "route not found"})
		return
	}
	writeJSON(w, http.StatusOK, response{Success: true, Message: "Welcome to Mini Cache Server"})
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, response{Success: true, Message: "healthy"})
}

func (s *server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req setRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Key == "" {
		writeJSON(w, http.StatusBadRequest, response{Message: "key is required"})
		return
	}
	if req.TTLSeconds < 0 {
		writeJSON(w, http.StatusBadRequest, response{Message: "ttl_seconds must not be negative"})
		return
	}

	s.cache.Set(req.Key, req.Value, ttlFromSeconds(req.TTLSeconds))
	writeJSON(w, http.StatusCreated, response{Success: true, Message: "added successfully", Key: req.Key})
}

func (s *server) handleGet(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")

	val, err := s.cache.Get(key)
	if err != nil {
		writeCacheError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response{Success: true, Key: key, Value: &val})
}

func (s *server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req setRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.TTLSeconds < 0 {
		writeJSON(w, http.StatusBadRequest, response{Message: "ttl_seconds must not be negative"})
		return
	}

	key := r.PathValue("key")
	s.cache.Set(key, req.Value, ttlFromSeconds(req.TTLSeconds))
	writeJSON(w, http.StatusOK, response{Success: true, Message: "item updated successfully", Key: key})
}

func (s *server) handleDelete(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")

	if err := s.cache.Delete(key); err != nil {
		writeCacheError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response{Success: true, Message: "item removed successfully", Key: key})
}

func ttlFromSeconds(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer r.Body.Close()

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, response{Message: "invalid request body"})
		return false
	}
	return true
}

func writeCacheError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrKeyNotFound) {
		writeJSON(w, http.StatusNotFound, response{Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusInternalServerError, response{Message: "internal server error"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("failed to write response: %v", err)
	}
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start))
	})
}

func main() {
	addr := flag.String("addr", ":31100", "HTTP listen address")
	capacity := flag.Int("capacity", 10, "maximum number of cache entries")
	flag.Parse()

	cache, err := NewLRUCache(*capacity)
	if err != nil {
		log.Fatalf("failed to create cache: %v", err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           (&server{cache: cache}).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("Mini Cache Server listening on %s (capacity %d)", *addr, *capacity)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
