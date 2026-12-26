// Command mcp is a minimal read-only MCP stdio adapter exposing
// get_transaction_trace, fetch_customer_history, and check_velocity_signals.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"payments-demo/internal/mcp"
)

type stubReader struct{}

func (stubReader) GetTransactionTrace(_ context.Context, paymentID string) (mcp.TransactionTrace, error) {
	return mcp.TransactionTrace{PaymentID: paymentID, Status: "NOT_CONFIGURED"}, nil
}

func (stubReader) FetchCustomerHistory(_ context.Context, customerID string) (mcp.CustomerHistory, error) {
	return mcp.CustomerHistory{CustomerID: customerID}, nil
}

func (stubReader) CheckVelocitySignals(_ context.Context, customerID string) (mcp.VelocitySignals, error) {
	return mcp.VelocitySignals{CustomerID: customerID}, nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	srv := mcp.NewServer(stubReader{})
	enc := json.NewEncoder(os.Stdout)
	scanner := bufio.NewScanner(os.Stdin)

	for scanner.Scan() {
		var req rpcRequest
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			logger.Error("invalid json-rpc request", "error", err)
			continue
		}
		resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "tools/list":
			resp.Result = map[string]any{"tools": srv.Tools()}
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				resp.Error = &struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				}{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)}
			} else if out, err := srv.Call(context.Background(), p.Name, p.Arguments); err != nil {
				resp.Error = &struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				}{Code: -32602, Message: err.Error()}
			} else {
				resp.Result = out
			}
		default:
			resp.Error = &struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}{Code: -32601, Message: "method not found"}
		}
		if err := enc.Encode(resp); err != nil {
			logger.Error("encode response", "error", err)
			return
		}
	}
}
