package main

import (
	"counter/cache"
	"counter/utils"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strings"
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

func listenAddr() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	if strings.HasPrefix(port, ":") {
		return port
	}
	return ":" + port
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

func main() {
	defer cache.Rdb.Close()

	addr := listenAddr()
	log.Printf("Server listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux()))
}

func handler(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "Welcome to the Counter Service!")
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

	if key == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "key is required"})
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
