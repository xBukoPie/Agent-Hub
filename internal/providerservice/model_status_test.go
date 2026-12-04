package providerservice

import (
	"errors"
	"net/http"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

type lifecycleAPIError struct { status int; code, message string }
func (e lifecycleAPIError) Error() string { return e.message }
func (e lifecycleAPIError) HTTPStatusCode() int { return e.status }
func (e lifecycleAPIError) ProviderCode() string { return e.code }
func (e lifecycleAPIError) ProviderMessage() string { return e.message }
func (e lifecycleAPIError) RetryDelay() string { return "" }

func TestModelStatusForRuntimeError(t *testing.T) {
	cases := []struct { name string; err error; want modelgateway.ModelStatus }{
		{"plan restriction", lifecycleAPIError{http.StatusForbidden,"forbidden","model not available on this plan; upgrade for access"}, modelgateway.ModelStatusUnavailable},
		{"model not found", lifecycleAPIError{http.StatusNotFound,"model_not_found","unknown model"}, modelgateway.ModelStatusUnavailable},
		{"quota exhausted", lifecycleAPIError{http.StatusTooManyRequests,"quota_exceeded","monthly quota exceeded"}, modelgateway.ModelStatusExhausted},
		{"rate limited", lifecycleAPIError{http.StatusTooManyRequests,"rate_limit","too many requests"}, modelgateway.ModelStatusTemporaryError},
		{"server error", lifecycleAPIError{http.StatusServiceUnavailable,"overloaded","temporarily unavailable"}, modelgateway.ModelStatusTemporaryError},
		{"non provider error", errors.New("invalid request"), ""},
	}
	for _, tc := range cases { t.Run(tc.name,func(t *testing.T) {
		if got:=modelStatusForRuntimeError(tc.err); got!=tc.want { t.Fatalf("status = %q, want %q",got,tc.want) }
	}) }
}

