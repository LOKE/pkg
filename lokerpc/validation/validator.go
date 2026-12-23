package validation

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/LOKE/pkg/errors"
	"github.com/LOKE/pkg/lokerpc"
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

func WithValidator[Req any, Res any](v *Validator, method lokerpc.StandardMethod[Req, Res]) lokerpc.StandardMethod[Req, Res] {
	return func(ctx context.Context, r Req) (Res, error) {
		if err := v.validate.Struct(r); err != nil {
			var res Res
			return res, v.translateError(err)
		}

		return method(ctx, r)
	}
}

func WithVoidValidator[Req any](v *Validator, method lokerpc.VoidMethod[Req]) lokerpc.VoidMethod[Req] {
	return func(ctx context.Context, r Req) error {
		if err := v.validate.Struct(r); err != nil {
			return v.translateError(err)
		}

		return method(ctx, r)
	}
}
