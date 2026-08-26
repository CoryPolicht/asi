// Command product-owner-runner exposes exactly one authenticated, read-only
// Product Owner operation for n8n. It has no generic command execution route.
package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/skillrun"
	_ "github.com/corypolicht/asi/internal/skillrun/product-owner-report"
)

const operationPath = "/v1/operations/product-owner-report:v1"

type dispatchFunc func(string, string, []string, io.Reader, io.Writer) error

type server struct {
	token     string
	vaultRoot string
	dispatch  dispatchFunc
}

type reportRequest struct {
	Umbrella string `json:"umbrella"`
	Ref      string `json:"ref"`
}

func main() {
	token := strings.TrimSpace(os.Getenv("PRODUCT_OWNER_RUNNER_TOKEN"))
	vaultRoot := strings.TrimSpace(os.Getenv("PRODUCT_OWNER_VAULT_ROOT"))
	if token == "" || vaultRoot == "" {
		log.Fatal("PRODUCT_OWNER_RUNNER_TOKEN and PRODUCT_OWNER_VAULT_ROOT are required")
	}
	address := strings.TrimSpace(os.Getenv("PRODUCT_OWNER_RUNNER_ADDR"))
	if address == "" {
		address = ":8091"
	}
	handler := newHandler(token, vaultRoot, skillrun.Dispatch)
	httpServer := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       65 * time.Second,
		WriteTimeout:      65 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	log.Printf("product-owner-runner listening on %s", address)
	log.Fatal(httpServer.ListenAndServe())
}

func newHandler(token, vaultRoot string, dispatch dispatchFunc) http.Handler {
	s := server{token: token, vaultRoot: vaultRoot, dispatch: dispatch}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok","operation":"product-owner-report:v1"}`)
	})
	mux.HandleFunc("POST "+operationPath, s.handleReport)
	return mux
}

func (s server) handleReport(w http.ResponseWriter, r *http.Request) {
	if !validBearer(r.Header.Get("Authorization"), s.token) {
		writeError(w, http.StatusUnauthorized, "invalid bearer token")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request reportRequest
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := ensureEOF(decoder); err != nil {
		writeError(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	request.Umbrella = strings.TrimSpace(request.Umbrella)
	if request.Umbrella == "" {
		writeError(w, http.StatusBadRequest, "umbrella is required")
		return
	}
	if request.Ref != "" && request.Ref != "main" {
		writeError(w, http.StatusBadRequest, "only ref main is supported")
		return
	}
	var output bytes.Buffer
	args := []string{"--vault-root", s.vaultRoot, "--umbrella", request.Umbrella}
	if err := s.dispatch("product-owner-report", "v1", args, strings.NewReader(""), &output); err != nil {
		writeError(w, http.StatusInternalServerError, "report operation failed")
		return
	}
	var result any
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		writeError(w, http.StatusInternalServerError, "report operation returned invalid JSON")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func validBearer(header, token string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := []byte(strings.TrimSpace(strings.TrimPrefix(header, prefix)))
	expected := []byte(token)
	return len(provided) == len(expected) && subtle.ConstantTimeCompare(provided, expected) == 1
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return fmt.Errorf("extra JSON value")
	}
	return err
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
