package mpesa

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"time"

	"backend/models"
)

type Config struct {
	ConsumerKey    string
	ConsumerSecret string
	Passkey        string
	BusinessShort  string
	Environment    string // "sandbox" or "production"
	CallbackURL    string
}

type Client struct {
	config Config
}

func NewClient(cfg Config) *Client {
	if cfg.Environment == "" {
		cfg.Environment = "sandbox"
	}
	return &Client{config: cfg}
}

func (c *Client) getBaseURL() string {
	return "https://sandbox.safaricom.co.ke"
}

func (c *Client) GeneratePassword(timestamp string) string {
	str := c.config.BusinessShort + c.config.Passkey + timestamp
	return base64.StdEncoding.EncodeToString([]byte(str))
}

func (c *Client) GetAuthToken() (string, error) {
	url := fmt.Sprintf("%s/oauth/v1/generate?grant_type=client_credentials", c.getBaseURL())
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}

	auth := base64.StdEncoding.EncodeToString([]byte(c.config.ConsumerKey + ":" + c.config.ConsumerSecret))
	req.Header.Add("Authorization", "Basic "+auth)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("[Daraja OAuth] Request error: %v\n", err)
		return "", err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode != http.StatusOK {
		fmt.Printf("[Daraja OAuth Failed] HTTP %d: %s\n", resp.StatusCode, string(body))
		return "", fmt.Errorf("Daraja OAuth error HTTP %d: %s", resp.StatusCode, string(body))
	}

	var res struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   string `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		fmt.Printf("[Daraja OAuth JSON Error] %v, Body: %s\n", err, string(body))
		return "", err
	}
	return res.AccessToken, nil
}

func (c *Client) InitiateSTKPush(phone string, amount float64, accountRef string) (*models.STKPushResponse, error) {
	timestamp := time.Now().Format("20060102150405")
	password := c.GeneratePassword(timestamp)

	token, err := c.GetAuthToken()
	if err != nil {
		fmt.Printf("[Daraja STK] OAuth failed: %v\n", err)
		return nil, fmt.Errorf("Daraja Auth Failed: %v", err)
	}

	url := fmt.Sprintf("%s/mpesa/stkpush/v1/processrequest", c.getBaseURL())
	
	// Normalize phone number (Format: 2547XXXXXXXX)
	if len(phone) > 0 && phone[0] == '0' {
		phone = "254" + phone[1:]
	} else if len(phone) > 0 && phone[0] == '+' {
		phone = phone[1:]
	}

	reqBody := map[string]interface{}{
		"BusinessShortCode": c.config.BusinessShort,
		"Password":          password,
		"Timestamp":         timestamp,
		"TransactionType":   "CustomerPayBillOnline",
		"Amount":            int(amount),
		"PartyA":            phone,
		"PartyB":            c.config.BusinessShort,
		"PhoneNumber":       phone,
		"CallBackURL":       c.config.CallbackURL,
		"AccountReference":  accountRef,
		"TransactionDesc":   "Smart Liquid Dispenser Payment",
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return nil, err
	}

	req.Header.Add("Authorization", "Bearer "+token)
	req.Header.Add("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	fmt.Printf("[Daraja STK Response] HTTP %d: %s\n", resp.StatusCode, string(body))

	var darajaResp struct {
		MerchantRequestID   string `json:"MerchantRequestID"`
		CheckoutRequestID   string `json:"CheckoutRequestID"`
		ResponseCode        string `json:"ResponseCode"`
		ResponseDescription string `json:"ResponseDescription"`
		CustomerMessage     string `json:"CustomerMessage"`
	}

	if err := json.Unmarshal(body, &darajaResp); err != nil {
		return nil, err
	}

	txID := fmt.Sprintf("TXN-%d", time.Now().UnixNano())
	return &models.STKPushResponse{
		Success:         darajaResp.ResponseCode == "0",
		TransactionID:   txID,
		CheckoutRequest: darajaResp.CheckoutRequestID,
		Message:         darajaResp.CustomerMessage,
	}, nil
}
