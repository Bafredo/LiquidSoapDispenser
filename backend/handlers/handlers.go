package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"backend/models"
	"backend/mpesa"
	"backend/mqtt"
	"backend/store"
)

type APIHandler struct {
	store       *store.Store
	mpesaClient *mpesa.Client
	mqttService *mqtt.MQTTService
}

func NewAPIHandler(s *store.Store, m *mpesa.Client, mq *mqtt.MQTTService) *APIHandler {
	return &APIHandler{
		store:       s,
		mpesaClient: m,
		mqttService: mq,
	}
}

func respondJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}

func (h *APIHandler) RegisterDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var dev models.Device
	if err := json.NewDecoder(r.Body).Decode(&dev); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if dev.ID == "" {
		respondError(w, http.StatusBadRequest, "deviceId is required")
		return
	}

	if err := h.store.RegisterDevice(&dev); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to register device")
		return
	}

	respondJSON(w, http.StatusCreated, dev)
}

func (h *APIHandler) ListDevices(w http.ResponseWriter, r *http.Request) {
	devices := h.store.ListDevices()
	respondJSON(w, http.StatusOK, devices)
}

func (h *APIHandler) InitiateSTKPush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req models.STKPushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	if req.DeviceID == "" || req.Phone == "" || req.Amount <= 0 {
		respondError(w, http.StatusBadRequest, "Invalid deviceId, phone, or amount")
		return
	}

	resp, err := h.mpesaClient.InitiateSTKPush(req.Phone, req.Amount, req.DeviceID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Immediately notify MQTT for testing / immediate payment simulation
	h.mqttService.PublishPaymentSuccess(req.DeviceID, resp.TransactionID)

	respondJSON(w, http.StatusOK, resp)
}

func (h *APIHandler) MpesaCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var callback models.DarajaCallback
	if err := json.NewDecoder(r.Body).Decode(&callback); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid callback format")
		return
	}

	stk := callback.Body.StkCallback
	if stk.ResultCode == 0 {
		// Payment success!
		fmt.Printf("[M-Pesa Callback] Payment Success! CheckoutRequestID: %s\n", stk.CheckoutRequestID)
		// Extract device info & notify MQTT
		h.mqttService.PublishPaymentSuccess("DSP001", stk.CheckoutRequestID)
	} else {
		fmt.Printf("[M-Pesa Callback] Payment Failed/Cancelled: %s\n", stk.ResultDesc)
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "received"})
}

func (h *APIHandler) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var tx models.Transaction
	if err := json.NewDecoder(r.Body).Decode(&tx); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if tx.ID == "" {
		tx.ID = fmt.Sprintf("TXN-%d", time.Now().UnixNano())
	}
	if tx.Status == "" {
		tx.Status = "COMPLETED"
	}

	if err := h.store.SaveTransaction(&tx); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to save transaction")
		return
	}

	respondJSON(w, http.StatusCreated, tx)
}

func (h *APIHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	txs := h.store.ListTransactions()
	respondJSON(w, http.StatusOK, txs)
}

func (h *APIHandler) ProcessRefill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var refill models.RefillRecord
	if err := json.NewDecoder(r.Body).Decode(&refill); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	if refill.DeviceID == "" || refill.AddedVolume <= 0 {
		respondError(w, http.StatusBadRequest, "Invalid deviceId or addedVolume")
		return
	}

	refill.ID = fmt.Sprintf("REF-%d", time.Now().UnixNano())
	if err := h.store.SaveRefill(&refill); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to record refill")
		return
	}

	respondJSON(w, http.StatusCreated, refill)
}

func (h *APIHandler) UpdateDeviceConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// Route: /api/v1/devices/{id}/config
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 {
		respondError(w, http.StatusBadRequest, "Invalid device path")
		return
	}
	deviceID := parts[4]

	var cfg models.SystemConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	if cfg.PricePerLitre > 0 {
		h.store.UpdateDevicePrice(deviceID, cfg.PricePerLitre)
		h.mqttService.PublishPriceUpdate(deviceID, cfg.PricePerLitre)
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "Configuration updated successfully"})
}

func (h *APIHandler) GetSalesReport(w http.ResponseWriter, r *http.Request) {
	txs := h.store.ListTransactions()
	var totalRevenue float64
	var totalVolume float64

	for _, tx := range txs {
		totalRevenue += tx.AmountPaid
		totalVolume += tx.DispensedVolume
	}

	report := map[string]interface{}{
		"totalTransactions": len(txs),
		"totalRevenueKES":   totalRevenue,
		"totalDispensedL":   totalVolume,
		"generatedAt":       time.Now(),
	}

	respondJSON(w, http.StatusOK, report)
}

func (h *APIHandler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"status": "online",
		"time":   time.Now(),
	})
}
