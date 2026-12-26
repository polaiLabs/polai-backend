package stellar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	TestnetPassphrase = "Test SDF Network ; September 2015"
	PublicPassphrase  = "Public Global Stellar Network ; September 2015"
)

type NetworkConfig struct {
	Network           string
	SorobanRPCURL     string
	HorizonURL        string
	ContractID        string
	CollateralTokenID string
}

type NetworkInfo struct {
	Network           string `json:"network"`
	NetworkPassphrase string `json:"network_passphrase"`
	SorobanRPCURL     string `json:"soroban_rpc_url"`
	HorizonURL        string `json:"horizon_url"`
	ContractID        string `json:"contract_id"`
	CollateralTokenID string `json:"collateral_token_id"`
	RPCStatus         string `json:"rpc_status"`
	LatestLedger      uint64 `json:"latest_ledger"`
	ProtocolVersion   uint32 `json:"protocol_version"`
	CoreVersion       string `json:"core_version,omitempty"`
}

type Client struct {
	cfg        NetworkConfig
	httpClient *http.Client
}

func NewClient(cfg NetworkConfig) *Client {
	if cfg.Network == "" {
		cfg.Network = "TESTNET"
	}
	if cfg.SorobanRPCURL == "" {
		cfg.SorobanRPCURL = "https://soroban-testnet.stellar.org"
	}
	if cfg.HorizonURL == "" {
		cfg.HorizonURL = "https://horizon-testnet.stellar.org"
	}
	return &Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) WithHTTPClient(hc *http.Client) *Client {
	c.httpClient = hc
	return c
}

func (c *Client) Passphrase() string {
	if strings.EqualFold(c.cfg.Network, "PUBLIC") || strings.EqualFold(c.cfg.Network, "MAINNET") {
		return PublicPassphrase
	}
	return TestnetPassphrase
}

type rpcReq struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int         `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) rpcCall(ctx context.Context, method string, params interface{}, out interface{}) error {
	payload, err := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.SorobanRPCURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("soroban rpc http %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// GetNetworkInfo fetches live health, ledger sequence, and Stellar protocol version from Soroban RPC.
func (c *Client) GetNetworkInfo(ctx context.Context) NetworkInfo {
	info := NetworkInfo{
		Network:           strings.ToUpper(c.cfg.Network),
		NetworkPassphrase: c.Passphrase(),
		SorobanRPCURL:     c.cfg.SorobanRPCURL,
		HorizonURL:        c.cfg.HorizonURL,
		ContractID:        c.cfg.ContractID,
		CollateralTokenID: c.cfg.CollateralTokenID,
		RPCStatus:         "unreachable",
	}

	var healthResp struct {
		Result *struct {
			Status       string `json:"status"`
			LatestLedger uint64 `json:"latestLedger"`
		} `json:"result"`
		Error *rpcErr `json:"error"`
	}
	if err := c.rpcCall(ctx, "getHealth", nil, &healthResp); err == nil && healthResp.Result != nil {
		info.RPCStatus = healthResp.Result.Status
		info.LatestLedger = healthResp.Result.LatestLedger
	}

	var ledgerResp struct {
		Result *struct {
			Sequence        uint64 `json:"sequence"`
			ProtocolVersion uint32 `json:"protocolVersion"`
		} `json:"result"`
	}
	if err := c.rpcCall(ctx, "getLatestLedger", nil, &ledgerResp); err == nil && ledgerResp.Result != nil {
		if ledgerResp.Result.Sequence > 0 {
			info.LatestLedger = ledgerResp.Result.Sequence
		}
		info.ProtocolVersion = ledgerResp.Result.ProtocolVersion
		if info.RPCStatus == "unreachable" {
			info.RPCStatus = "healthy"
		}
	}

	var versionResp struct {
		Result *struct {
			Version         string `json:"version"`
			ProtocolVersion uint32 `json:"protocol_version"`
		} `json:"result"`
	}
	if err := c.rpcCall(ctx, "getVersionInfo", nil, &versionResp); err == nil && versionResp.Result != nil {
		info.CoreVersion = versionResp.Result.Version
		if info.ProtocolVersion == 0 {
			info.ProtocolVersion = versionResp.Result.ProtocolVersion
		}
	}

	return info
}

// VerifyTransactionSuccess confirms a Stellar transaction hash finalized with status SUCCESS on Soroban RPC.
func (c *Client) VerifyTransactionSuccess(ctx context.Context, txHash string) error {
	if err := ValidateTxHash(txHash); err != nil {
		return err
	}

	var txResp struct {
		Result *struct {
			Status string `json:"status"`
		} `json:"result"`
		Error *rpcErr `json:"error"`
	}

	if err := c.rpcCall(ctx, "getTransaction", map[string]string{"hash": txHash}, &txResp); err != nil {
		return fmt.Errorf("failed to query Soroban RPC for transaction: %w", err)
	}
	if txResp.Error != nil {
		return fmt.Errorf("soroban rpc error %d: %s", txResp.Error.Code, txResp.Error.Message)
	}
	if txResp.Result == nil || txResp.Result.Status != "SUCCESS" {
		status := "NOT_FOUND"
		if txResp.Result != nil && txResp.Result.Status != "" {
			status = txResp.Result.Status
		}
		return errors.New("stellar transaction is not finalized with SUCCESS status (status=" + status + ")")
	}
	return nil
}
