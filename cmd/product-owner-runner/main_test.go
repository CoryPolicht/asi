package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestReportOperationIsAuthenticatedAndNarrow(t *testing.T) {
	var gotSkill, gotAction string
	var gotArgs []string
	dispatch := func(skill, action string, args []string, _ io.Reader, out io.Writer) error {
		gotSkill, gotAction, gotArgs = skill, action, append([]string(nil), args...)
		_, _ = io.WriteString(out, `{"operation":"product-owner-report","version":"v1"}`)
		return nil
	}
	handler := newHandler("secret", "/vault", dispatch)

	unauthorized := httptest.NewRequest(http.MethodPost, operationPath, bytes.NewBufferString(`{"umbrella":"ADP"}`))
	unauthorizedResult := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedResult, unauthorized)
	if unauthorizedResult.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d", unauthorizedResult.Code)
	}

	request := httptest.NewRequest(http.MethodPost, operationPath, bytes.NewBufferString(`{"umbrella":"HomeLab-Infrastructure","ref":"main"}`))
	request.Header.Set("Authorization", "Bearer secret")
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	if result.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", result.Code, result.Body.String())
	}
	wantArgs := []string{"--vault-root", "/vault", "--umbrella", "HomeLab-Infrastructure"}
	if gotSkill != "product-owner-report" || gotAction != "v1" || !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("dispatch=(%q,%q,%v), want product-owner-report,v1,%v", gotSkill, gotAction, gotArgs, wantArgs)
	}
	var response map[string]any
	if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["version"] != "v1" {
		t.Fatalf("response=%v", response)
	}
}

func TestReportOperationRejectsUnknownFieldsAndNonMainRefs(t *testing.T) {
	handler := newHandler("secret", "/vault", func(string, string, []string, io.Reader, io.Writer) error {
		t.Fatal("dispatch must not run")
		return nil
	})
	for _, body := range []string{`{"umbrella":"ADP","command":"whoami"}`, `{"umbrella":"ADP","ref":"feature"}`} {
		request := httptest.NewRequest(http.MethodPost, operationPath, bytes.NewBufferString(body))
		request.Header.Set("Authorization", "Bearer secret")
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, request)
		if result.Code != http.StatusBadRequest {
			t.Fatalf("body=%s status=%d", body, result.Code)
		}
	}
}

func TestOnlyDeclaredRoutesExist(t *testing.T) {
	handler := newHandler("secret", "/vault", nil)
	request := httptest.NewRequest(http.MethodPost, "/v1/operations/shell", nil)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	if result.Code != http.StatusNotFound {
		t.Fatalf("status=%d", result.Code)
	}
}
