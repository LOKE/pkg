// Package validator checks structs against their `validate` tags. It wraps
// go-playground/validator with LOKE's error format, JSON field names and decimal
// support.
package validator

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/LOKE/pkg/errors"
	enlocale "github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
	en_translations "github.com/go-playground/validator/v10/translations/en"
	"github.com/shopspring/decimal"
)

type Validator struct {
	validate   *validator.Validate
	translator ut.Translator
}

func NewValidator() (*Validator, error) {
	validate := validator.New(validator.WithRequiredStructEnabled())
	validate.RegisterCustomTypeFunc(func(field reflect.Value) interface{} {
		if d, ok := field.Interface().(decimal.Decimal); ok {
			return d.InexactFloat64()
		}
		return nil
	}, decimal.Decimal{})
	validate.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" || name == "" {
			return fld.Name
		}
		return name
	})

	uni := ut.New(enlocale.New(), enlocale.New())
	trans, found := uni.GetTranslator("en")
	if !found {
		return nil, fmt.Errorf("failed to get english validator translator")
	}
	if err := en_translations.RegisterDefaultTranslations(validate, trans); err != nil {
		return nil, fmt.Errorf("failed to register validator translations: %w", err)
	}

	return &Validator{
		validate:   validate,
		translator: trans,
	}, nil
}

func (v *Validator) RegisterStructValidation(fn validator.StructLevelFunc, types ...any) {
	v.validate.RegisterStructValidation(fn, types...)
}

func (v *Validator) RegisterAlias(alias, tags string) {
	v.validate.RegisterAlias(alias, tags)
}

// Struct checks s against its `validate` tags. Validation failures are returned
// as a public invalid_argument error that wraps [validator.ValidationErrors].
func (v *Validator) Struct(s any) error {
	if err := v.validate.Struct(s); err != nil {
		return v.translateError(err)
	}
	return nil
}

func (v *Validator) translateError(err error) error {
	verrs, ok := errors.AsType[validator.ValidationErrors](err)
	if !ok || v.translator == nil {
		return err
	}

	var b strings.Builder
	for i, verr := range verrs {
		if i > 0 {
			b.WriteString(", ")
		}
		msg := verr.Translate(v.translator)
		// should a translation not be found fall back to saying the field is invalid
		if msg == verr.Error() {
			msg = fmt.Sprintf("%s is invalid (%s)", verr.Field(), verr.Tag())
		}
		b.WriteString(msg)
	}
	return errors.WrapWithPublicMessage(err, "invalid_argument", b.String())
}

// WithValidator wraps method so that it's only called with a valid request.
func WithValidator[Req any, Res any](v *Validator, method func(context.Context, Req) (Res, error)) func(context.Context, Req) (Res, error) {
	return func(ctx context.Context, r Req) (Res, error) {
		if err := v.Struct(r); err != nil {
			var res Res
			return res, err
		}

		return method(ctx, r)
	}
}

// WithVoidValidator is [WithValidator] for methods that only return an error.
func WithVoidValidator[Req any](v *Validator, method func(context.Context, Req) error) func(context.Context, Req) error {
	return func(ctx context.Context, r Req) error {
		if err := v.Struct(r); err != nil {
			return err
		}

		return method(ctx, r)
	}
}
