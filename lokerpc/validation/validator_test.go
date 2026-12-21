package validation

import (
	"context"
	"strings"
	"testing"
)

type testReq struct {
	OrganizationUID string `json:"organizationUid" validate:"required,min=1"`
}

type testRes struct {
	OK bool
}

func TestWithValidator_RejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	called := false
	method := WithValidator(validatorMiddleware, func(ctx context.Context, req testReq) (testRes, error) {
		called = true
		return testRes{OK: true}, nil
	})

	got, err := method(context.Background(), testReq{OrganizationUID: ""})
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	if !strings.Contains(err.Error(), "organizationUid") {
		t.Fatalf("expected error to reference json field name, got: %v", err)
	}
	if got != (testRes{}) {
		t.Fatalf("expected zero-value response, got %+v", got)
	}
	if called {
		t.Fatal("expected wrapped method not to be called on validation failure")
	}
}

func TestWithValidator_AllowsValidRequest(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	called := false
	method := WithValidator(validatorMiddleware, func(ctx context.Context, req testReq) (testRes, error) {
		called = true
		return testRes{OK: true}, nil
	})

	got, err := method(context.Background(), testReq{OrganizationUID: "org-1"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !called {
		t.Fatal("expected wrapped method to be called")
	}
	if got != (testRes{OK: true}) {
		t.Fatalf("unexpected response: %+v", got)
	}
}

type missingJSONTagReq struct {
	OrganizationUID string `validate:"required,min=1"`
}

func TestWithValidator_ValidationErrorFallsBackToFieldNameWhenJSONTagMissing(t *testing.T) {
	t.Parallel()

	validatorMiddleware, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}

	method := WithValidator(validatorMiddleware, func(ctx context.Context, req missingJSONTagReq) (testRes, error) {
		return testRes{OK: true}, nil
	})

	_, err = method(context.Background(), missingJSONTagReq{OrganizationUID: ""})
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	if !strings.Contains(err.Error(), "OrganizationUID") {
		t.Fatalf("expected error to reference struct field name, got: %v", err)
	}
}
