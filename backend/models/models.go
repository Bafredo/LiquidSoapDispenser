package models

import "time"

// Device represents a dispenser unit in the system
type Device struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Location        string    `json:"location"`
	OwnerPhone      string    `json:"ownerPhone"`
	PricePerLitre   float64   `json:"pricePerLitre"`
	TankCapacity    float64   `json:"tankCapacity"`
	RemainingVolume float64   `json:"remainingVolume"`
	Status          string    `json:"status"` // ACTIVE, INACTIVE, OFFLINE
	LastSeen        time.Time `json:"lastSeen"`
	CreatedAt       time.Time `json:"createdAt"`
}

// Transaction represents a completed liquid sale
type Transaction struct {
	ID              string    `json:"id"`
	DeviceID        string    `json:"deviceId"`
	AmountPaid      float64   `json:"amountPaid"`
	PricePerLitre   float64   `json:"pricePerLitre"`
	PurchasedVolume float64   `json:"purchasedVolume"`
	DispensedVolume float64   `json:"dispensedVolume"`
	RemainingVolume float64   `json:"remainingVolume"`
	Confidence      float64   `json:"confidence"`
	Status          string    `json:"status"` // COMPLETED, FORFEITED, FAILED
	CreatedAt       time.Time `json:"createdAt"`
}

// STKPushRequest represents request body from dispenser or web app
type STKPushRequest struct {
	DeviceID string  `json:"deviceId"`
	Phone    string  `json:"phone"`
	Amount   float64 `json:"amount"`
	Litres   float64 `json:"litres"`
}

// STKPushResponse represents STK push initiation response
type STKPushResponse struct {
	Success         bool   `json:"success"`
	TransactionID   string `json:"transactionId"`
	CheckoutRequest string `json:"checkoutRequestId"`
	Message         string `json:"message"`
}

// DarajaCallback represents the M-Pesa STK Push callback payload
type DarajaCallback struct {
	Body struct {
		StkCallback struct {
			MerchantRequestID string `json:"MerchantRequestID"`
			CheckoutRequestID string `json:"CheckoutRequestID"`
			ResultCode        int    `json:"ResultCode"`
			ResultDesc        string `json:"ResultDesc"`
			CallbackMetadata  struct {
				Item []struct {
					Name  string      `json:"Name"`
					Value interface{} `json:"Value"`
				} `json:"Item"`
			} `json:"CallbackMetadata"`
		} `json:"stkCallback"`
	} `json:"Body"`
}

// RefillRecord represents a tank liquid refill log
type RefillRecord struct {
	ID          string    `json:"id"`
	DeviceID    string    `json:"deviceId"`
	AddedVolume float64   `json:"addedVolume"`
	TotalVolume float64   `json:"totalVolume"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"createdAt"`
}

// SystemConfig represents remote settings pushed to device
type SystemConfig struct {
	PricePerLitre   float64 `json:"pricePerLitre"`
	OwnerPhone      string  `json:"ownerPhone"`
	FlowRateLps     float64 `json:"flowRateLps"`
	LowStockThreshold float64 `json:"lowStockThreshold"`
}
