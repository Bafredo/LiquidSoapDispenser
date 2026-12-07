package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"backend/handlers"
	"backend/mpesa"
	"backend/mqtt"
	"backend/store"
)

func main() {
	port := flag.String("port", "8080", "HTTP Server Port")
	dataFile := flag.String("db", "data.json", "Persistence JSON data file")
	mqttAddr := flag.String("mqtt", "127.0.0.1:1883", "MQTT Broker Address")
	flag.Parse()

	log.Println("==================================================")
	log.Println(" Smart Liquid Dispensing System - Go Backend")
	log.Println("==================================================")

	// Initialize Store
	st, err := store.NewStore(*dataFile)
	if err != nil {
		log.Fatalf("Failed to initialize store: %v\n", err)
	}
	log.Printf("[Store] Loaded persistence data from '%s'\n", *dataFile)

	getEnv := func(key, fallback string) string {
		if val := os.Getenv(key); val != "" {
			return val
		}
		return fallback
	}

	// Initialize Daraja M-Pesa Client
	mpesaCfg := mpesa.Config{
		ConsumerKey:    getEnv("DARAJA_CONSUMER_KEY", ""),
		ConsumerSecret: getEnv("DARAJA_CONSUMER_SECRET", ""),
		Passkey:        getEnv("DARAJA_PASSKEY", ""),
		BusinessShort:  getEnv("DARAJA_SHORTCODE", "174379"),
		Environment:    getEnv("DARAJA_ENV", "sandbox"),
		CallbackURL:    getEnv("DARAJA_CALLBACK_URL", "http://localhost:8080/api/v1/payments/callback"),
	}
	mpesaClient := mpesa.NewClient(mpesaCfg)
	log.Println("[M-Pesa] Daraja Client initialized (Sandbox Mode).")

	// Initialize MQTT Service
	mqttSvc := mqtt.NewMQTTService(*mqttAddr)
	log.Printf("[MQTT] Service initialized with broker address: %s\n", *mqttAddr)

	// Initialize API Router
	apiHandler := handlers.NewAPIHandler(st, mpesaClient, mqttSvc)

	mux := http.NewServeMux()

	// Register Routes
	mux.HandleFunc("/health", apiHandler.HealthCheck)
	mux.HandleFunc("/api/v1/devices/register", apiHandler.RegisterDevice)
	mux.HandleFunc("/api/v1/devices", apiHandler.ListDevices)
	mux.HandleFunc("/api/v1/devices/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/devices" {
			apiHandler.ListDevices(w, r)
		} else {
			apiHandler.UpdateDeviceConfig(w, r)
		}
	})
	mux.HandleFunc("/api/v1/payments/stk", apiHandler.InitiateSTKPush)
	mux.HandleFunc("/api/v1/payments/callback", apiHandler.MpesaCallback)
	mux.HandleFunc("/api/v1/transactions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			apiHandler.CreateTransaction(w, r)
		} else {
			apiHandler.ListTransactions(w, r)
		}
	})
	mux.HandleFunc("/api/v1/refill", apiHandler.ProcessRefill)
	mux.HandleFunc("/api/v1/reports/sales", apiHandler.GetSalesReport)

	server := &http.Server{
		Addr:         ":" + *port,
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
	}

	// Channel to listen for interrupt signals
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("[HTTP] Server listening on port %s...\n", *port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[HTTP] Error starting server: %v\n", err)
		}
	}()

	<-stop
	log.Println("\n[HTTP] Shutting down server gracefully...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Fatalf("[HTTP] Forced shutdown: %v\n", err)
	}

	log.Println("[HTTP] Server stopped.")
}
