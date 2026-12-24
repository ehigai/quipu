package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"quipu/cache"
	"quipu/utils"
	"strings"
	"syscall"
	"time"
)

type CreateRequest struct {
	Domain string `json:"domain"`
	Key    string `json:"key"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type DeleteResponse struct {
	Deleted bool `json:"deleted"`
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// listenAddr returns the required listening address from PORT.
func listenAddr() (string, error) {
	port, ok := os.LookupEnv("PORT")
	port = strings.TrimSpace(port)
	if !ok || port == "" {
		return "", errors.New("PORT is required")
	}
	if strings.HasPrefix(port, ":") {
		return port, nil
	}
	return ":" + port, nil
}

// parseAllowedOrigins parses the required comma-separated CORS_ALLOWED_ORIGINS.
func parseAllowedOrigins() ([]string, error) {
	raw, ok := os.LookupEnv("CORS_ALLOWED_ORIGINS")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return nil, errors.New("CORS_ALLOWED_ORIGINS is required")
	}

	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	if len(origins) == 0 {
		return nil, errors.New("CORS_ALLOWED_ORIGINS must include at least one origin")
	}
	return origins, nil
}

func withCORS(next http.Handler, allowedOrigins []string) http.Handler {
	allowAll := false
	allowedSet := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if origin == "*" {
			allowAll = true
			break
		}
		allowedSet[origin] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		originAllowed := false

		if allowAll {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			originAllowed = true
		} else if origin != "" {
			w.Header().Add("Vary", "Origin")
			if _, ok := allowedSet[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				originAllowed = true
			}
		}

		if originAllowed {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Auth-Key, Authorization")
			w.Header().Set("Access-Control-Max-Age", "86400")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func extractAuthKey(r *http.Request) string {
	if key := strings.TrimSpace(r.Header.Get("X-Auth-Key")); key != "" {
		return key
	}

	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}

	return ""
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", handler)
	mux.HandleFunc("GET /healthz", healthzHandler)
	mux.HandleFunc("POST /create", createHandler)
	mux.HandleFunc("POST /create/{domain}/{key}", createHandler)
	mux.HandleFunc("POST /create/{key}", createHandler)
	mux.HandleFunc("GET /count/{domain}/{key}", incrementHandler)
	mux.HandleFunc("POST /count/{domain}/{key}", incrementHandler)
	mux.HandleFunc("GET /count/{key}", incrementHandler)
	mux.HandleFunc("POST /count/{key}", incrementHandler)
	mux.HandleFunc("GET /get/{domain}/{key}", getHandler)
	mux.HandleFunc("GET /get/{key}", getHandler)
	mux.HandleFunc("POST /reset/{domain}/{key}", resetHandler)
	mux.HandleFunc("POST /reset/{key}", resetHandler)
	mux.HandleFunc("DELETE /delete/{domain}/{key}", deleteHandler)
	mux.HandleFunc("DELETE /delete/{key}", deleteHandler)
	return mux
}

func newHandler(allowedOrigins []string) http.Handler {
	return withCORS(newMux(), allowedOrigins)
}

func main() {
	if err := utils.LoadEnvFile(".env"); err != nil {
		log.Fatalf("Failed to load .env: %v", err)
	}

	var configErrs []error

	addr, err := listenAddr()
	if err != nil {
		configErrs = append(configErrs, err)
	}

	allowedOrigins, err := parseAllowedOrigins()
	if err != nil {
		configErrs = append(configErrs, err)
	}

	if err := cache.Init(); err != nil {
		configErrs = append(configErrs, err)
	}

	if len(configErrs) > 0 {
		log.Fatalf("Invalid configuration:\n%v", errors.Join(configErrs...))
	}
	defer cache.Rdb.Close()

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := cache.Ping(startupCtx); err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           newHandler(allowedOrigins),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("Server listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down server...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown error: %v", err)
	}
}

func handler(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "Welcome to Quipu!")
}

func healthzHandler(w http.ResponseWriter, r *http.Request) {
	pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := cache.Ping(pingCtx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{Error: "redis unavailable"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func createHandler(w http.ResponseWriter, r *http.Request) {
	var domain, key string

	// 1. Try decoding JSON body if Content-Type is application/json
	if r.Body != nil {
		if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && mediaType == "application/json" {
			var req CreateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "invalid JSON body"})
				return
			}
			domain = req.Domain
			key = req.Key
		}
	}

	// 2. If not in body, look in path or query parameters
	if key == "" {
		domain, key = utils.GetDomainAndKey(r)
	}

	if domain == "" {
		domain = "default"
	}

	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
		return
	}

	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	counter, err := cache.CreateCounter(domain, key)
	if err != nil {
		if errors.Is(err, cache.ErrCounterExists) {
			writeJSON(w, http.StatusConflict, ErrorResponse{Error: "counter already exists"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, counter)
}

func incrementHandler(w http.ResponseWriter, r *http.Request) {
	domain, key := utils.GetDomainAndKey(r)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
		return
	}
	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	counter, err := cache.IncrDomainAndKey(domain, key)
	if err != nil {
		if errors.Is(err, cache.ErrCounterNotFound) {
			writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "counter not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, counter)
}

func getHandler(w http.ResponseWriter, r *http.Request) {
	domain, key := utils.GetDomainAndKey(r)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
		return
	}
	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	rKey := utils.CreateRedisKey(domain, key)
	counter, err := cache.Get(rKey)
	if err != nil {
		if errors.Is(err, cache.ErrCounterNotFound) {
			writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "counter not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, counter)
}

func resetHandler(w http.ResponseWriter, r *http.Request) {
	domain, key := utils.GetDomainAndKey(r)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
		return
	}
	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	authKey := extractAuthKey(r)
	if authKey == "" {
		writeJSON(w, http.StatusUnauthorized, ErrorResponse{Error: "auth key is required"})
		return
	}

	rKey := utils.CreateRedisKey(domain, key)
	counter, err := cache.Reset(rKey, authKey)
	if err != nil {
		switch {
		case errors.Is(err, cache.ErrCounterNotFound):
			writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "counter not found"})
		case errors.Is(err, cache.ErrUnauthorized):
			writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "invalid auth key"})
		default:
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		}
		return
	}

	writeJSON(w, http.StatusOK, counter)
}

func deleteHandler(w http.ResponseWriter, r *http.Request) {
	domain, key := utils.GetDomainAndKey(r)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
		return
	}
	if err := utils.ValidateDomainAndKey(domain, key); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	authKey := extractAuthKey(r)
	if authKey == "" {
		writeJSON(w, http.StatusUnauthorized, ErrorResponse{Error: "auth key is required"})
		return
	}

	rKey := utils.CreateRedisKey(domain, key)
	if err := cache.Delete(rKey, authKey); err != nil {
		switch {
		case errors.Is(err, cache.ErrCounterNotFound):
			writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "counter not found"})
		case errors.Is(err, cache.ErrUnauthorized):
			writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "invalid auth key"})
		default:
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: err.Error()})
		}
		return
	}

	writeJSON(w, http.StatusOK, DeleteResponse{Deleted: true})
}
