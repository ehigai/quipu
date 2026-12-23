package main

import (
	"counter/cache"
	"counter/utils"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
)

type CreateRequest struct {
	Domain string `json:"domain"`
	Key    string `json:"key"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func main() {
	defer cache.Rdb.Close()

	http.HandleFunc("/", handler)
	http.HandleFunc("/create", createHandler)
	http.HandleFunc("/create/{domain}/{key}", createHandler)
	http.HandleFunc("/create/{key}", createHandler)
	http.HandleFunc("/count/{domain}/{key}", incrementHandler)
	http.HandleFunc("/count/{key}", incrementHandler)
	http.HandleFunc("/get/{domain}/{key}", getHandler)
	http.HandleFunc("/get/{key}", getHandler)

	log.Println("Server listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		fmt.Fprintf(w, "Welcome to the Counter Service!")
		return
	}
	fmt.Fprintf(w, "Hello there, from %s!", r.URL.Path[1:])
}

func createHandler(w http.ResponseWriter, r *http.Request) {
	var domain, key string

	// 1. Try decoding JSON body if present and Content-Type contains application/json
	if r.Body != nil && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var req CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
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
