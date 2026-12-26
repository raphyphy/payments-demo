// Package api is the HTTP layer: auth, idempotency, handlers, error mapping.
package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"payments-demo/internal/idempotency"
	"payments-demo/internal/payments"
)

const maxBody = 64 << 10

// Config configures a Server.
type Config struct {
	Service     *payments.Service
	Idempotency *idempotency.Store
	Logger      *slog.Logger
	// Merchants maps an API key to a merchant ID. Keys come from the environment.
	Merchants map[string]string
	// RequestTimeout bounds the work done for one request, detached from the
	// client connection so a disconnect can't leave a payment half-done.
	RequestTimeout time.Duration
}

// Server serves the payments API.
type Server struct {
	cfg Config
}

// New returns a Server.
func New(cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.RequestTimeout == 0 {
		cfg.RequestTimeout = 30 * time.Second
	}
	return &Server{cfg: cfg}
}

// Handler returns the routed handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /customers/{customer_id}/cards", s.auth(s.createCard))
	mux.HandleFunc("GET /customers/{customer_id}/cards", s.auth(s.listCards))
	mux.HandleFunc("DELETE /customers/{customer_id}/cards/{card_id}", s.auth(s.deleteCard))
	mux.HandleFunc("POST /payments", s.auth(s.createPayment))
	mux.HandleFunc("POST /payments/{id}/capture", s.auth(s.capture))
	mux.HandleFunc("POST /payments/{id}/refunds", s.auth(s.refund))
	mux.HandleFunc("GET /payments/{id}", s.auth(s.getPayment))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return s.logRequests(s.recoverPanics(mux))
}

// ---- middleware -----------------------------------------------------------

type merchantHandler func(w http.ResponseWriter, r *http.Request, merchant string)

func (s *Server) auth(next merchantHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || tok == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		var merchant string
		for key, m := range s.cfg.Merchants { // compare against every key to avoid timing leaks
			if subtle.ConstantTimeCompare([]byte(tok), []byte(key)) == 1 {
				merchant = m
			}
		}
		if merchant == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid API key")
			return
		}
		next(w, r, merchant)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// logRequests logs method, route and status. It never logs headers or bodies,
// because bodies can carry card numbers.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.cfg.Logger.Info("request", "method", r.Method, "route", r.Pattern, "status", sw.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.cfg.Logger.Error("panic in handler", "route", r.Pattern, "panic", fmt.Sprint(v))
				writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- idempotency ----------------------------------------------------------

// result is what a handler produced. release means: do not store the response,
// free the key so the client can retry with it (unknown outcome, server error).
type result struct {
	code    int
	body    any
	release bool
}

func (s *Server) runIdempotent(w http.ResponseWriter, r *http.Request, merchant, hash string,
	fn func(ctx context.Context, key string) result) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 255 {
		writeError(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-Key header (1-255 chars) is required")
		return
	}
	ctx := r.Context()
	st, err := s.cfg.Idempotency.Begin(ctx, merchant, key, hash)
	if err != nil {
		s.cfg.Logger.Error("idempotency begin", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	switch st.Outcome {
	case idempotency.Mismatch:
		writeError(w, http.StatusUnprocessableEntity, "idempotency_key_reused",
			"this Idempotency-Key was used with a different request")
		return
	case idempotency.InFlight:
		writeError(w, http.StatusConflict, "request_in_flight", "a request with this Idempotency-Key is still in progress")
		return
	case idempotency.Replay:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Idempotent-Replayed", "true")
		w.WriteHeader(st.Code)
		_, _ = w.Write(st.Body)
		return
	}

	// Detach from the client connection: once we own the key, finish the work.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.RequestTimeout)
	defer cancel()
	res := fn(work, key)
	body, err := json.Marshal(res.body)
	if err != nil {
		s.cfg.Logger.Error("marshal response", "err", err)
		res = result{code: http.StatusInternalServerError, body: errBody("internal_error", "internal error"), release: true}
		body, _ = json.Marshal(res.body)
	}
	if res.release || res.code >= 500 {
		if err := s.cfg.Idempotency.Release(work, merchant, key); err != nil {
			s.cfg.Logger.Error("idempotency release", "err", err)
		}
	} else if err := s.cfg.Idempotency.Finish(work, merchant, key, res.code, body); err != nil {
		s.cfg.Logger.Error("idempotency finish", "err", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.code)
	_, _ = w.Write(body)
}

// deriveID makes a deterministic UUID (v5-shaped) from parts, so a retry of the
// same request resumes the same payment or refund instead of creating another.
func deriveID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s|", len(p), p)
	}
	b := h.Sum(nil)[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	x := hex.EncodeToString(b)
	return x[0:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}

func hashOf(parts ...any) string {
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ---- handlers: cards ------------------------------------------------------

func (s *Server) createCard(w http.ResponseWriter, r *http.Request, merchant string) {
	customer := r.PathValue("customer_id")
	var in payments.CardInput
	if !decode(w, r, &in) {
		return
	}
	fp, ok := s.cfg.Service.FingerprintOf(in.Number)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "card_invalid", "card number is not valid")
		return
	}
	// The request hash uses the fingerprint, never the card number. CVC is not
	// part of it: a retry with a different CVC is still the same request.
	hash := hashOf("POST", "/customers/cards", customer, fp, in.ExpMonth, in.ExpYear)
	s.runIdempotent(w, r, merchant, hash, func(ctx context.Context, _ string) result {
		c, err := s.cfg.Service.SaveCard(ctx, merchant, customer, in)
		if err != nil {
			return s.errorResult(err)
		}
		return result{code: http.StatusCreated, body: c}
	})
}

func (s *Server) listCards(w http.ResponseWriter, r *http.Request, merchant string) {
	cards, err := s.cfg.Service.ListCards(r.Context(), merchant, r.PathValue("customer_id"))
	if err != nil {
		res := s.errorResult(err)
		writeJSON(w, res.code, res.body)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": cards})
}

func (s *Server) deleteCard(w http.ResponseWriter, r *http.Request, merchant string) {
	err := s.cfg.Service.DeleteCard(r.Context(), merchant, r.PathValue("customer_id"), r.PathValue("card_id"))
	if err != nil {
		res := s.errorResult(err)
		writeJSON(w, res.code, res.body)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- handlers: payments ---------------------------------------------------

type createPaymentReq struct {
	CustomerID  string `json:"customer_id"`
	CardID      string `json:"card_id"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

func (s *Server) createPayment(w http.ResponseWriter, r *http.Request, merchant string) {
	var in createPaymentReq
	if !decode(w, r, &in) {
		return
	}
	hash := hashOf("POST", "/payments", in)
	s.runIdempotent(w, r, merchant, hash, func(ctx context.Context, key string) result {
		p, err := s.cfg.Service.CreatePayment(ctx, merchant, payments.CreatePaymentInput{
			ID: deriveID(merchant, "payment", key), CustomerID: in.CustomerID, CardID: in.CardID,
			Amount: in.AmountMinor, Currency: in.Currency})
		switch {
		case errors.Is(err, payments.ErrUnknownOutcome):
			return result{code: http.StatusAccepted, release: true, body: map[string]any{
				"payment": p,
				"error": map[string]string{"code": "outcome_unknown",
					"message": "the gateway outcome is not known yet; retry with the same Idempotency-Key"}}}
		case err != nil:
			return s.errorResult(err)
		case p.Status == payments.Failed:
			code := "card_declined"
			if p.FailureReason == string(payments.ReasonCardExpired) {
				code = "card_expired"
			}
			return result{code: http.StatusPaymentRequired, body: map[string]any{
				"payment": p,
				"error":   map[string]string{"code": code, "reason": p.FailureReason, "message": "the payment failed"}}}
		}
		return result{code: http.StatusCreated, body: p}
	})
}

func (s *Server) capture(w http.ResponseWriter, r *http.Request, merchant string) {
	id := r.PathValue("id")
	hash := hashOf("POST", "/payments/capture", id)
	s.runIdempotent(w, r, merchant, hash, func(ctx context.Context, _ string) result {
		p, err := s.cfg.Service.Capture(ctx, merchant, id)
		switch {
		case errors.Is(err, payments.ErrUnknownOutcome):
			return result{code: http.StatusAccepted, release: true, body: map[string]any{
				"payment": p, "error": map[string]string{"code": "outcome_unknown",
					"message": "the gateway outcome is not known yet; retry with the same Idempotency-Key"}}}
		case err != nil:
			return s.errorResult(err)
		}
		return result{code: http.StatusOK, body: p}
	})
}

type refundReq struct {
	AmountMinor int64 `json:"amount_minor"`
}

func (s *Server) refund(w http.ResponseWriter, r *http.Request, merchant string) {
	id := r.PathValue("id")
	var in refundReq
	if !decode(w, r, &in) {
		return
	}
	hash := hashOf("POST", "/payments/refunds", id, in)
	s.runIdempotent(w, r, merchant, hash, func(ctx context.Context, key string) result {
		ref, err := s.cfg.Service.Refund(ctx, merchant, id, deriveID(merchant, "refund", id, key), in.AmountMinor)
		switch {
		case errors.Is(err, payments.ErrUnknownOutcome):
			return result{code: http.StatusAccepted, release: true, body: map[string]any{
				"refund": ref, "error": map[string]string{"code": "outcome_unknown",
					"message": "the gateway outcome is not known yet; retry with the same Idempotency-Key"}}}
		case err != nil:
			return s.errorResult(err)
		case ref.Status == "FAILED":
			return result{code: http.StatusPaymentRequired, body: map[string]any{
				"refund": ref, "error": map[string]string{"code": "card_declined", "reason": ref.FailureReason,
					"message": "the refund failed"}}}
		}
		return result{code: http.StatusCreated, body: ref}
	})
}

func (s *Server) getPayment(w http.ResponseWriter, r *http.Request, merchant string) {
	p, err := s.cfg.Service.GetPayment(r.Context(), merchant, r.PathValue("id"))
	if err != nil {
		res := s.errorResult(err)
		writeJSON(w, res.code, res.body)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// ---- errors and JSON ------------------------------------------------------

func (s *Server) errorResult(err error) result {
	var dup *payments.DuplicateCardError
	var decl *payments.DeclinedError
	switch {
	case errors.As(err, &dup):
		b := errBody("card_duplicate", "this card is already saved for the customer")
		b["error"].(map[string]any)["existing_card_id"] = dup.ExistingID
		return result{code: http.StatusConflict, body: b}
	case errors.As(err, &decl):
		b := errBody("card_declined", "declined")
		b["error"].(map[string]any)["reason"] = string(decl.Reason)
		return result{code: http.StatusPaymentRequired, body: b}
	case errors.Is(err, payments.ErrCardInvalid):
		return result{code: http.StatusUnprocessableEntity, body: errBody("card_invalid", "card details are not valid")}
	case errors.Is(err, payments.ErrCardExpired):
		return result{code: http.StatusUnprocessableEntity, body: errBody("card_expired", "the card is expired")}
	case errors.Is(err, payments.ErrCardNotFound):
		return result{code: http.StatusNotFound, body: errBody("card_not_found", "card not found")}
	case errors.Is(err, payments.ErrPaymentNotFound):
		return result{code: http.StatusNotFound, body: errBody("payment_not_found", "payment not found")}
	case errors.Is(err, payments.ErrInvalidState):
		return result{code: http.StatusConflict, body: errBody("invalid_state", err.Error())}
	case errors.Is(err, payments.ErrRefundExceeds):
		return result{code: http.StatusUnprocessableEntity, body: errBody("refund_exceeds_captured", err.Error())}
	case errors.Is(err, payments.ErrInvalidInput):
		return result{code: http.StatusBadRequest, body: errBody("invalid_request", err.Error())}
	}
	s.cfg.Logger.Error("unhandled error", "err", err)
	return result{code: http.StatusInternalServerError, release: true, body: errBody("internal_error", "internal error")}
}

func errBody(code, msg string) map[string]any {
	return map[string]any{"error": map[string]any{"code": code, "message": msg}}
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errBody(code, msg))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// decode reads a strict JSON body. On failure it writes a 400 and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "could not read body")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		// Never echo the decoder error: it can quote parts of the body.
		writeError(w, http.StatusBadRequest, "invalid_request", "body is not valid JSON for this endpoint")
		return false
	}
	return true
}
