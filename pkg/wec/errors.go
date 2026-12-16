package wec

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// FieldError is one entry of a validation error's "fields" list.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// APIError is the public API's one error shape:
// {"error": {"code", "message", "request_id", "fields"?, ...extras}}.
type APIError struct {
	Status    int
	Code      string
	Message   string
	RequestID string
	Fields    []FieldError
	// Extra holds the other keys the error carried, e.g. "available" names
	// for an unknown_zone, "quoted_total" for launch_price_changed. It is nil
	// when the answer wasn't in the API's error shape (a proxy's page).
	Extra map[string]any
	// NoRoute says the API has no such call, rather than no such resource: an
	// environment without prepaid plans has none of the plan and price routes.
	NoRoute bool
}

func (e *APIError) Error() string {
	msg := e.Code + ": " + e.Message
	if e.RequestID != "" {
		msg += " (request " + e.RequestID + ")"
	}
	return msg
}

// IsCode reports whether err is an APIError with the given code.
func IsCode(err error, code string) bool {
	apiErr, ok := err.(*APIError)
	return ok && apiErr.Code == code
}

// IsNoRoute reports whether err says the API doesn't have the call at all.
func IsNoRoute(err error) bool {
	apiErr, ok := err.(*APIError)
	return ok && apiErr.NoRoute
}

func (e *APIError) noRoute(method, path string) {
	e.NoRoute = true
	e.Message = fmt.Sprintf("This WEC environment's API has no %s %s; it may not have prepaid plans", method, path)
}

// getQuote reads a quote whose path, without the route, the API takes for a
// resource called "quote" and answers with an ordinary Not Found. What is
// priced was found before, so that answer can only mean the route is missing.
func (c *Client) getQuote(ctx context.Context, path string, query url.Values, out any) error {
	err := c.get(ctx, path, query, out)
	if apiErr, ok := err.(*APIError); ok && apiErr.Status == http.StatusNotFound && apiErr.Code == "not_found" {
		apiErr.noRoute(http.MethodGet, path)
	}
	return err
}

func parseError(resp *http.Response, data []byte) *APIError {
	apiErr := &APIError{Status: resp.StatusCode, RequestID: resp.Header.Get("X-Request-Id")}

	var envelope struct {
		Error map[string]json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Error == nil {
		// Not ours (a proxy page, a gateway timeout): keep what we know.
		apiErr.Code = strings.ReplaceAll(strings.ToLower(http.StatusText(resp.StatusCode)), " ", "_")
		apiErr.Message = fmt.Sprintf("the server answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		return apiErr
	}

	apiErr.Extra = map[string]any{}
	for key, raw := range envelope.Error {
		switch key {
		case "code":
			_ = json.Unmarshal(raw, &apiErr.Code)
		case "message":
			_ = json.Unmarshal(raw, &apiErr.Message)
		case "request_id":
			_ = json.Unmarshal(raw, &apiErr.RequestID)
		case "fields":
			_ = json.Unmarshal(raw, &apiErr.Fields)
		default:
			var v any
			if json.Unmarshal(raw, &v) == nil {
				apiErr.Extra[key] = v
			}
		}
	}
	// The router's own answers carry only the status text; a route that finds
	// nothing says what it looked for.
	if (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) &&
		apiErr.Message == http.StatusText(resp.StatusCode) {
		method, path := "", ""
		if resp.Request != nil {
			method, path = resp.Request.Method, strings.TrimPrefix(resp.Request.URL.Path, APIPrefix)
		}
		apiErr.noRoute(method, path)
	}
	return apiErr
}
