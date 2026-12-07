package store

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"
	"sync"
	"time"

	"backend/models"
)

type Store struct {
	mu           sync.RWMutex
	dataFile     string
	Devices      map[string]*models.Device      `json:"devices"`
	Transactions map[string]*models.Transaction `json:"transactions"`
	Refills      map[string]*models.RefillRecord`json:"refills"`
}

func NewStore(dataFile string) (*Store, error) {
	s := &Store{
		dataFile:     dataFile,
		Devices:      make(map[string]*models.Device),
		Transactions: make(map[string]*models.Transaction),
		Refills:      make(map[string]*models.RefillRecord),
	}

	// Initialize default device if file doesn't exist
	if _, err := os.Stat(dataFile); os.IsNotExist(err) {
		s.Devices["DSP001"] = &models.Device{
			ID:              "DSP001",
			Name:            "Default Dispenser #1",
			Location:        "Main Station",
			OwnerPhone:      "+254712345678",
			PricePerLitre:   150.0,
			TankCapacity:    100.0,
			RemainingVolume: 85.0,
			Status:          "ACTIVE",
			LastSeen:        time.Now(),
			CreatedAt:       time.Now(),
		}
		s.saveUnlocked()
	} else {
		data, err := ioutil.ReadFile(dataFile)
		if err == nil {
			json.Unmarshal(data, s)
		}
	}
	return s, nil
}

func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveUnlocked()
}

func (s *Store) saveUnlocked() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return ioutil.WriteFile(s.dataFile, data, 0644)
}

func (s *Store) RegisterDevice(dev *models.Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dev.CreatedAt = time.Now()
	dev.LastSeen = time.Now()
	if dev.Status == "" {
		dev.Status = "ACTIVE"
	}
	s.Devices[dev.ID] = dev
	return s.saveUnlocked()
}

func (s *Store) GetDevice(id string) (*models.Device, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	dev, ok := s.Devices[id]
	return dev, ok
}

func (s *Store) ListDevices() []*models.Device {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*models.Device, 0, len(s.Devices))
	for _, dev := range s.Devices {
		list = append(list, dev)
	}
	return list
}

func (s *Store) SaveTransaction(tx *models.Transaction) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx.CreatedAt = time.Now()
	s.Transactions[tx.ID] = tx

	// Update device remaining volume
	if dev, ok := s.Devices[tx.DeviceID]; ok {
		dev.RemainingVolume = tx.RemainingVolume
		dev.LastSeen = time.Now()
	}
	return s.saveUnlocked()
}

func (s *Store) ListTransactions() []*models.Transaction {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]*models.Transaction, 0, len(s.Transactions))
	for _, tx := range s.Transactions {
		list = append(list, tx)
	}
	return list
}

func (s *Store) SaveRefill(refill *models.RefillRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	refill.CreatedAt = time.Now()
	s.Refills[refill.ID] = refill

	if dev, ok := s.Devices[refill.DeviceID]; ok {
		dev.RemainingVolume += refill.AddedVolume
		if dev.RemainingVolume > dev.TankCapacity {
			dev.RemainingVolume = dev.TankCapacity
		}
		refill.TotalVolume = dev.RemainingVolume
	}

	return s.saveUnlocked()
}

func (s *Store) UpdateDevicePrice(deviceID string, price float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	dev, ok := s.Devices[deviceID]
	if !ok {
		return fmt.Errorf("device not found")
	}
	dev.PricePerLitre = price
	return s.saveUnlocked()
}
