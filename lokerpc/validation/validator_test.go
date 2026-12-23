package validation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LOKE/pkg/errors"
	"github.com/go-playground/validator/v10"
	"github.com/shopspring/decimal"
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

func newTestValidator(t *testing.T) *Validator {
	t.Helper()

	v, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to build validator middleware: %v", err)
	}
	return v
}

func assertInvalid[Req any](t *testing.T, v *Validator, req Req, want string) {
	t.Helper()

	method := WithVoidValidator(v, func(ctx context.Context, req Req) error {
		t.Error("expected wrapped method not to be called on validation failure")
		return nil
	})

	err := method(context.Background(), req)
	if err == nil || err.Error() != want {
		t.Fatalf("expected error %q, got %v", want, err)
	}
	if !errors.IsPublic(err) || errors.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("expected public invalid_argument error, got %#v", err)
	}
}

func TestValidationError_ExposesFailedFields(t *testing.T) {
	t.Parallel()

	type req struct {
		To string `json:"to" validate:"email"`
	}

	method := WithVoidValidator(newTestValidator(t), func(context.Context, req) error { return nil })

	verrs, ok := errors.AsType[validator.ValidationErrors](method(context.Background(), req{To: "not-an-email"}))
	if !ok || len(verrs) != 1 {
		t.Fatalf("expected one wrapped validation error, got %v", verrs)
	}
	if verrs[0].Field() != "to" || verrs[0].Tag() != "email" {
		t.Fatalf("expected to/email to fail, got %s/%s", verrs[0].Field(), verrs[0].Tag())
	}
}

func TestValidationError_DefaultMessageWithoutTranslation(t *testing.T) {
	t.Parallel()

	type req struct {
		ID string `json:"id" validate:"uuid_rfc4122"`
	}

	assertInvalid(t, newTestValidator(t), req{ID: "x"}, "id is invalid (uuid_rfc4122)")
}

func TestValidationError_UntranslatedTag(t *testing.T) {
	t.Parallel()

	v := newTestValidator(t)
	v.RegisterStructValidation(func(sl validator.StructLevel) {
		sl.ReportError("", "other", "Other", "untranslated", "")
	}, testReq{})

	assertInvalid(t, v, testReq{}, "organizationUid is a required field, other is invalid (untranslated)")
}

func TestValidationError_FieldNamesAndNestedStructs(t *testing.T) {
	t.Parallel()

	type req struct {
		WithOptions string  `json:"withOptions,omitempty" validate:"required"`
		Hidden      string  `json:"-" validate:"required"`
		Nested      testReq `json:"nested" validate:"required"`
	}

	assertInvalid(t, newTestValidator(t), req{},
		"withOptions is a required field, Hidden is a required field, nested is a required field")
}

func TestValidationError_AliasAndDecimal(t *testing.T) {
	t.Parallel()

	type req struct {
		Amount int             `json:"amount" validate:"amount"`
		Rate   decimal.Decimal `json:"rate" validate:"min=0"`
	}

	v := newTestValidator(t)
	v.RegisterAlias("amount", "min=0,max=100")

	assertInvalid(t, v, req{Amount: -1, Rate: decimal.NewFromInt(-1)},
		"amount must be 0 or greater, rate must be 0 or greater")
}

func TestValidation_DecimalBounds(t *testing.T) {
	t.Parallel()

	type req struct {
		Rate decimal.Decimal `json:"rate" validate:"gt=0,lte=0.1"`
	}

	method := WithVoidValidator(newTestValidator(t), func(context.Context, req) error { return nil })

	for rate, valid := range map[string]bool{
		"-0.01": false,
		"0":     false,
		"0.01":  true,
		"0.1":   true,
		"0.11":  false,
		"1e400": false,
	} {
		if err := method(context.Background(), req{decimal.RequireFromString(rate)}); (err == nil) != valid {
			t.Errorf("rate %s: valid = %v, want %v (err: %v)", rate, err == nil, valid, err)
		}
	}
}

// We leverage gte (greater than or equal to) and other helpers from go-playground/validator
// These use the float type to run comparisons, whereas our RPC endpoints use the custom shopspring/decimal type.
// As part of making these interoperable we run a lossy conversion from the arbitrary precesion decimal to float64.
// These test cases define the limits on this precision.
func TestValidation_DecimalRoundsOntoBound(t *testing.T) {
	t.Parallel()

	type req struct {
		Value decimal.Decimal `json:"value" validate:"gte=1"`
	}

	method := WithVoidValidator(newTestValidator(t), func(context.Context, req) error { return nil })

	for value, valid := range map[string]bool{
		"0.99999999999999994": false, // 17 decimal places, rounds down
		"0.99999999999999995": true,  // 17 decimal places, rounds up to 1
	} {
		if err := method(context.Background(), req{decimal.RequireFromString(value)}); (err == nil) != valid {
			t.Errorf("value %s: valid = %v, want %v (err: %v)", value, err == nil, valid, err)
		}
	}
}

func TestValidation_DecimalHugeExponent(t *testing.T) {
	t.Parallel()

	// Expanding this would use hundreds of megabytes, so decimal has to reject it.
	var d decimal.Decimal
	if err := json.Unmarshal([]byte("1e1000000000"), &d); err == nil {
		t.Fatal("expected a huge exponent to be rejected when decoding")
	}
}
