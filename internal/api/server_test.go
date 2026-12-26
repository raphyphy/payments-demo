package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"payments-demo/internal/api"
	"payments-demo/internal/gateway"
	"payments-demo/internal/idempotency"
	"payments-demo/internal/ledger"
	"payments-demo/internal/payments"
	"payments-demo/internal/testdb"
)

const testAPIKey = "test-merchant-key"
const testMerchant = "m_test"

var testFPKey = []byte("0123456789abcdef0123456789abcdef")

type env struct {
	t      *testing.T
	db     *testdb.DB
	gw     *gateway.Sim
	now    time.Time
	mu     sync.Mutex
	srv    *httptest.Server
	logs   *bytes.Buffer
	client *http.Client
	ledger *ledger.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := testdb.New(t)
	e := &env{
		t:      t,
		db:     d,
		now:    time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC),
		logs:   &bytes.Buffer{},
		client: &http.Client{Timeout: 10 * time.Second},
		ledger: ledger.NewStore(d.App),
	}
	e.gw = gateway.NewSim(func() time.Time {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.now
	})
	svc, err := payments.NewService(payments.Config{
		Pool:           d.App,
		Ledger:         e.ledger,
		Gateway:        e.gw,
		GatewayName:    "sim",
		FingerprintKey: testFPKey,
		Now: func() time.Time {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.now
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	idem := idempotency.NewStore(d.App, 5*time.Second)
	logger := slog.New(slog.NewTextHandler(e.logs, nil))
	h := api.New(api.Config{
		Service:     svc,
		Idempotency: idem,
		Logger:      logger,
		Merchants:   map[string]string{testAPIKey: testMerchant},
	}).Handler()
	e.srv = httptest.NewServer(h)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func (e *env) do(method, path, key string, body any) (*http.Response, []byte) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, r)
	if err != nil {
		e.t.Fatalf("new req: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testAPIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read body: %v", err)
	}
	return resp, out
}

func (e *env) saveCard(customer, pan string, expMonth, expYear int, key string) string {
	e.t.Helper()
	resp, body := e.do(http.MethodPost, "/customers/"+customer+"/cards", key, map[string]any{
		"number": pan, "exp_month": expMonth, "exp_year": expYear, "cvc": "123",
	})
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("saveCard status=%d body=%s", resp.StatusCode, body)
	}
	var c struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &c); err != nil {
		e.t.Fatalf("decode card: %v", err)
	}
	return c.ID
}

func TestAuth(t *testing.T) {
	e := newEnv(t)
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/customers/c1/cards", nil)
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token: status=%d, want 401", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, e.srv.URL+"/customers/c1/cards", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err = e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token: status=%d, want 401", resp.StatusCode)
	}
}

func TestSavedCardsDuplicateExpiryAndDelete(t *testing.T) {
	e := newEnv(t)
	cardID := e.saveCard("c1", gateway.PANOK, 12, 2027, "k-save-1")

	// Raw PAN must be in the gateway vault, never in logs.
	if !e.gw.VaultContains(gateway.PANOK) {
		t.Fatal("gateway vault should contain PAN")
	}
	if strings.Contains(e.logs.String(), gateway.PANOK) {
		t.Fatalf("logs leaked PAN: %s", e.logs.String())
	}

	// Duplicate for same customer -> 409 with existing_card_id.
	resp, body := e.do(http.MethodPost, "/customers/c1/cards", "k-save-dup", map[string]any{
		"number": gateway.PANOK, "exp_month": 12, "exp_year": 2027, "cvc": "123",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("dup status=%d body=%s", resp.StatusCode, body)
	}
	var dup struct {
		Error struct {
			Code           string `json:"code"`
			ExistingCardID string `json:"existing_card_id"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &dup)
	if dup.Error.Code != "card_duplicate" || dup.Error.ExistingCardID != cardID {
		t.Fatalf("dup body=%+v want card_duplicate %s", dup, cardID)
	}

	// Same card on a different customer is allowed and recorded as a sighting.
	_ = e.saveCard("c2", gateway.PANOK, 12, 2027, "k-save-c2")
	var sightings int
	if err := e.db.Owner.QueryRow(context.Background(), `SELECT count(*) FROM card_sightings`).Scan(&sightings); err != nil {
		t.Fatal(err)
	}
	if sightings != 2 {
		t.Fatalf("card_sightings=%d, want 2", sightings)
	}

	// Expired card rejected on save.
	resp, body = e.do(http.MethodPost, "/customers/c1/cards", "k-exp", map[string]any{
		"number": gateway.PANDoNotHonor, "exp_month": 11, "exp_year": 2026, "cvc": "123",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expired save status=%d body=%s", resp.StatusCode, body)
	}

	// Delete and re-save succeeds.
	resp, _ = e.do(http.MethodDelete, "/customers/c1/cards/"+cardID, "", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status=%d, want 204", resp.StatusCode)
	}
	_ = e.saveCard("c1", gateway.PANOK, 12, 2027, "k-save-again")
}

func TestPaymentLifecycleAndLedger(t *testing.T) {
	e := newEnv(t)
	cardID := e.saveCard("c1", gateway.PANOK, 12, 2027, "k-card")

	// Authorize.
	resp, body := e.do(http.MethodPost, "/payments", "k-pay-1", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 1000, "currency": "USD",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pay status=%d body=%s", resp.StatusCode, body)
	}
	var p struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(body, &p)
	if p.Status != "AUTHORIZED" {
		t.Fatalf("status=%s, want AUTHORIZED", p.Status)
	}

	// Idempotent replay.
	resp, _ = e.do(http.MethodPost, "/payments", "k-pay-1", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 1000, "currency": "USD",
	})
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay status=%d header=%q", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"))
	}
	if e.gw.Calls("authorize") != 1 {
		t.Fatalf("authorize calls=%d, want 1", e.gw.Calls("authorize"))
	}

	// Same key, different body -> 422.
	resp, _ = e.do(http.MethodPost, "/payments", "k-pay-1", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 2000, "currency": "USD",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch status=%d, want 422", resp.StatusCode)
	}

	// Capture.
	resp, body = e.do(http.MethodPost, "/payments/"+p.ID+"/capture", "k-cap-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("capture status=%d body=%s", resp.StatusCode, body)
	}

	// Partial refund 400, then 600, then 1 (should fail).
	resp, body = e.do(http.MethodPost, "/payments/"+p.ID+"/refunds", "k-ref-1", map[string]any{"amount_minor": 400})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("refund1 status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.do(http.MethodPost, "/payments/"+p.ID+"/refunds", "k-ref-2", map[string]any{"amount_minor": 600})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("refund2 status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.do(http.MethodPost, "/payments/"+p.ID+"/refunds", "k-ref-3", map[string]any{"amount_minor": 1})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("refund3 status=%d body=%s, want 422", resp.StatusCode, body)
	}

	// After full capture + full refund, net balance is 0.
	bal, err := e.ledger.Balance(context.Background(), payments.AccountGatewayReceivable, "USD")
	if err != nil || bal != 0 {
		t.Fatalf("gateway_receivable balance=%d err=%v, want 0", bal, err)
	}
}

func TestConcurrentRefundsNeverExceedCaptured(t *testing.T) {
	e := newEnv(t)
	cardID := e.saveCard("c1", gateway.PANOK, 12, 2027, "k-card")

	_, body := e.do(http.MethodPost, "/payments", "k-pay", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 1000, "currency": "USD",
	})
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &p)
	e.do(http.MethodPost, "/payments/"+p.ID+"/capture", "k-cap", nil)

	const n = 10
	var wg sync.WaitGroup
	var ok atomic.Int64
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, _ := e.do(http.MethodPost, "/payments/"+p.ID+"/refunds", "k-r-"+string(rune('a'+i)),
				map[string]any{"amount_minor": 300})
			if resp.StatusCode == http.StatusCreated {
				ok.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if ok.Load() != 3 { // 3 * 300 = 900 <= 1000, 4th would be 1200
		t.Fatalf("succeeded refunds=%d, want 3", ok.Load())
	}
}

func TestExpiredAtChargeTimeAndDeclines(t *testing.T) {
	e := newEnv(t)
	// Valid now (Dec 2026), expires next month.
	cardID := e.saveCard("c1", gateway.PANOK, 12, 2026, "k-exp-later")
	e.advance(40 * 24 * time.Hour) // Jan/Feb 2027

	resp, body := e.do(http.MethodPost, "/payments", "k-pay-exp", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 500, "currency": "USD",
	})
	if resp.StatusCode != http.StatusPaymentRequired || !strings.Contains(string(body), "card_expired") {
		t.Fatalf("expired charge status=%d body=%s", resp.StatusCode, body)
	}

	// Gateway declines.
	cases := []struct {
		pan    string
		reason string
	}{
		{gateway.PANDoNotHonor, "do_not_honor"},
		{gateway.PANInsufficientFunds, "insufficient_funds"},
		{gateway.PANStolen, "stolen_card"},
		{gateway.PANExpiredAtGateway, "expired_card"},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			cid := e.saveCard("c1", tc.pan, 12, 2027, "k-c-"+tc.reason)
			r, b := e.do(http.MethodPost, "/payments", "k-p-"+tc.reason, map[string]any{
				"customer_id": "c1", "card_id": cid, "amount_minor": 500, "currency": "USD",
			})
			if r.StatusCode != http.StatusPaymentRequired || !strings.Contains(string(b), tc.reason) {
				t.Fatalf("status=%d body=%s want 402 %s", r.StatusCode, b, tc.reason)
			}
		})
	}
}

func TestUnknownOutcomeResumesWithoutDoubleCharge(t *testing.T) {
	e := newEnv(t)
	cardID := e.saveCard("c1", gateway.PANUnknownOutcome, 12, 2027, "k-unk-card")

	resp, body := e.do(http.MethodPost, "/payments", "k-unk-pay", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 500, "currency": "USD",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("first attempt status=%d body=%s, want 202", resp.StatusCode, body)
	}

	// Retry with the same key: gateway replays its stored auth ref, no second charge.
	resp, body = e.do(http.MethodPost, "/payments", "k-unk-pay", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 500, "currency": "USD",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("retry status=%d body=%s, want 201", resp.StatusCode, body)
	}
	if e.gw.Calls("authorize") != 1 {
		t.Fatalf("authorize calls=%d, want 1", e.gw.Calls("authorize"))
	}
}

func TestInFlightIdempotencyReturns409(t *testing.T) {
	e := newEnv(t)
	cardID := e.saveCard("c1", gateway.PANOK, 12, 2027, "k-card")

	entered := make(chan struct{})
	release := make(chan struct{})
	e.gw.BeforeAuthorize = func(context.Context) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
	}

	done := make(chan int, 1)
	go func() {
		resp, _ := e.do(http.MethodPost, "/payments", "k-inflight", map[string]any{
			"customer_id": "c1", "card_id": cardID, "amount_minor": 500, "currency": "USD",
		})
		done <- resp.StatusCode
	}()
	<-entered
	resp, _ := e.do(http.MethodPost, "/payments", "k-inflight", map[string]any{
		"customer_id": "c1", "card_id": cardID, "amount_minor": 500, "currency": "USD",
	})
	close(release)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("in-flight status=%d, want 409", resp.StatusCode)
	}
	if code := <-done; code != http.StatusCreated {
		t.Fatalf("first request status=%d, want 201", code)
	}
}
