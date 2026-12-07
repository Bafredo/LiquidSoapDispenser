package mqtt

import (
	"encoding/json"
	"fmt"
	"log"
	"time"
	 mqtt "github.com/eclipse/paho.mqtt.golang"
)

type MQTTService struct {
    client mqtt.Client
}

func NewMQTTService(brokerAddr string) *MQTTService {
    opts := mqtt.NewClientOptions()
    opts.AddBroker("tcp://" + brokerAddr)
    opts.SetClientID("soap-backend")
    opts.SetCleanSession(true)
    opts.SetAutoReconnect(true)
    opts.SetConnectRetry(true)

    opts.OnConnect = func(c mqtt.Client) {
        log.Println("[MQTT] Connected to broker.")
    }

    opts.OnConnectionLost = func(c mqtt.Client, err error) {
        log.Printf("[MQTT] Connection lost: %v", err)
    }

    client := mqtt.NewClient(opts)

    token := client.Connect()
    token.Wait()

    if err := token.Error(); err != nil {
        log.Fatalf("MQTT connection failed: %v", err)
    }

    return &MQTTService{
        client: client,
    }
}
type CommandPayload struct {
	Command       string    `json:"command"`
	Status        string    `json:"status,omitempty"`
	TransactionID string    `json:"transactionId,omitempty"`
	Price         float64   `json:"price,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
}

func (m *MQTTService) PublishPaymentSuccess(deviceID, txID string) error {

    payload := CommandPayload{
        Command:       "PAYMENT_SUCCESS",
        Status:        "PAYMENT_SUCCESS",
        TransactionID: txID,
        Timestamp:     time.Now(),
    }

    data, err := json.Marshal(payload)
    if err != nil {
        return err
    }

    topic := fmt.Sprintf("devices/%s/payment", deviceID)

    token := m.client.Publish(topic, 1, false, data)
    token.Wait()

    if err := token.Error(); err != nil {
        return err
    }

    log.Printf("Published to %s", topic)

    return nil
}

func (m *MQTTService) PublishPriceUpdate(deviceID string, price float64) error {
	topic := fmt.Sprintf("devices/%s/commands", deviceID)

token := m.client.Publish(topic, 1, false, price)
token.Wait()

if err := token.Error(); err != nil {
    return err
}

log.Printf("Published UPDATE_PRICE to %s", topic)

return nil
}

func (m *MQTTService) PublishReboot(deviceID string) error {
	payload := CommandPayload{
		Command:   "REBOOT",
		Timestamp: time.Now(),
	}
	data, _ := json.Marshal(payload)
	log.Printf("[MQTT] Published REBOOT to topic devices/%s/commands: %s\n", deviceID, string(data))
	return nil
}


