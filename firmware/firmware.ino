/*
 * Smart Liquid Dispensing System - Production Firmware
 * Single-file implementation for Arduino IDE (ESP32-S3 DevKit-1)
 *
 * Pinout Mapping:
 * - LCD I2C: SDA -> GPIO 8, SCL -> GPIO 9
 * - HX711 Load Cell: DT -> GPIO 35, SCK -> GPIO 36
 * - Pump Relay: GPIO 4
 * - SIM800L GPRS/SMS: TX -> GPIO 16, RX -> GPIO 17, RESET -> GPIO 18
 * - 4x4 Matrix Keypad: Rows -> GPIO 5, 6, 7, 10 | Cols -> GPIO 11, 12, 13, 14
 * - Buzzer: GPIO 15
 * - Status LED: GPIO 21
 */

#include <Arduino.h>
#include <Wire.h>
#include <WiFi.h>
#include <HTTPClient.h>
#include <PubSubClient.h>
#include <LiquidCrystal_I2C.h>
#include <Keypad.h>
#include <HX711.h>
#include <Preferences.h>
#include <ArduinoJson.h>

// ==========================================
// PIN DEFINITIONS
// ==========================================
#define PIN_LCD_SDA       8
#define PIN_LCD_SCL       9
#define PIN_HX711_DT      35
#define PIN_HX711_SCK     36
#define PIN_RELAY         4
#define PIN_SIM_TX        16
#define PIN_SIM_RX        17
#define PIN_SIM_RESET     18
#define PIN_BUZZER        15
#define PIN_LED_STATUS    21

// Keypad Pins
#define KEYPAD_R1         5
#define KEYPAD_R2         6
#define KEYPAD_R3         7
#define KEYPAD_R4         10
#define KEYPAD_C1         11
#define KEYPAD_C2         12
#define KEYPAD_C3         13
#define KEYPAD_C4         14

// ==========================================
// CONSTANTS & HARDWARE CONFIG
// ==========================================
const byte KEYPAD_ROWS = 4;
const byte KEYPAD_COLS = 4;
char keypadKeys[KEYPAD_ROWS][KEYPAD_COLS] = {
  {'1', '2', '3', 'A'},
  {'7', '8', '9', 'C'},
  {'4', '5', '6', 'B'},
  {'*', '0', '#', 'D'}
};
byte rowPins[KEYPAD_ROWS] = {KEYPAD_R1, KEYPAD_R2, KEYPAD_R3, KEYPAD_R4};
byte colPins[KEYPAD_COLS] = {KEYPAD_C1, KEYPAD_C2, KEYPAD_C3, KEYPAD_C4};

// Default Configuration values
struct SystemConfig {
  char deviceId[32] = "DSP001";
  char wifiSSID[64] = "YOUR_WIFI_SSID";
  char wifiPass[64] = "YOUR_WIFI_PASSWORD";
  char apiBaseUrl[128] = "http://YOUR_SERVER_IP:8080/api/v1";
  char mqttServer[64] = "YOUR_MQTT_BROKER";
  int mqttPort = 1883;
  char ownerPhone[16] = "+254700000000";
  float pricePerLitre = 1.0;
  float flowRateLps = 0.05; // Flow rate in litres per second (peristaltic pump calibration)
  float loadCellScale = 420.0;
  float tankCapacity = 100.0; // Litres
  float remainingVolume = 85.0; // Litres
  float lowStockThreshold = 10.0; // Litres
};

// State Machine States
enum State {
  STATE_BOOT,
  STATE_READY,
  STATE_ENTER_VOLUME,
  STATE_CALCULATE_PRICE,
  STATE_ENTER_PHONE,
  STATE_PAYMENT_PENDING,
  STATE_PAYMENT_SUCCESS,
  STATE_READY_TO_DISPENSE,
  STATE_DISPENSING,
  STATE_PAUSED,
  STATE_FINISHED,
  STATE_REPORT
};

// ==========================================
// GLOBAL OBJECTS & VARIABLES
// ==========================================
LiquidCrystal_I2C lcd(0x27, 16, 2);
Keypad keypad = Keypad(makeKeymap(keypadKeys), rowPins, colPins, KEYPAD_ROWS, KEYPAD_COLS);
HX711 scale;
Preferences preferences;
WiFiClient espClient;
PubSubClient mqttClient(espClient);
HardwareSerial simSerial(2);

SystemConfig config;
State currentState = STATE_BOOT;

// Transaction runtime variables
String inputBuffer = "";
float targetVolume = 0.0;
float calculatedPrice = 0.0;
String customerPhone = "";
String currentTxId = "";
float dispensedVolume = 0.0;
unsigned long pumpStartTime = 0;
unsigned long totalPumpRunTimeMs = 0;
float startWeightGrams = 0.0;
float endWeightGrams = 0.0;
bool isPaymentApproved = false;

// Network & timing flags
bool isGsmConnected = false;
bool isWifiConnected = false;
unsigned long lastNetworkCheck = 0;
unsigned long lastHeartbeat = 0;
unsigned long paymentWaitStartTime = 0;
const unsigned long PAYMENT_TIMEOUT_MS = 120000; // 2 minutes timeout for M-Pesa

// ==========================================
// UTILITY FUNCTIONS & HARDWARE CONTROL
// ==========================================

void beep(int ms = 80) {
  digitalWrite(PIN_BUZZER, HIGH);
  delay(ms);
  digitalWrite(PIN_BUZZER, LOW);
}

void setStatusLed(bool on) {
  digitalWrite(PIN_LED_STATUS, on ? HIGH : LOW);
}

void setPump(bool run) {
  digitalWrite(PIN_RELAY, run ? HIGH : LOW);
}

void loadConfiguration() {
  preferences.begin("dispenser", true);
  String devId = preferences.getString("devId", config.deviceId);
  String ssid = preferences.getString("wifiSSID", config.wifiSSID);
  String pass = preferences.getString("wifiPass", config.wifiPass);
  String url = preferences.getString("apiUrl", config.apiBaseUrl);
  String mqtt = preferences.getString("mqttServer", config.mqttServer);
  String phone = preferences.getString("ownerPhone", config.ownerPhone);
  
  devId.toCharArray(config.deviceId, sizeof(config.deviceId));
  ssid.toCharArray(config.wifiSSID, sizeof(config.wifiSSID));
  pass.toCharArray(config.wifiPass, sizeof(config.wifiPass));
  url.toCharArray(config.apiBaseUrl, sizeof(config.apiBaseUrl));
  mqtt.toCharArray(config.mqttServer, sizeof(config.mqttServer));
  phone.toCharArray(config.ownerPhone, sizeof(config.ownerPhone));

  config.pricePerLitre = preferences.getFloat("price", config.pricePerLitre);
  config.flowRateLps = preferences.getFloat("flowRate", config.flowRateLps);
  config.loadCellScale = preferences.getFloat("lcScale", config.loadCellScale);
  config.tankCapacity = preferences.getFloat("tankCap", config.tankCapacity);
  config.remainingVolume = preferences.getFloat("remVol", config.remainingVolume);
  preferences.end();
  Serial.println("[Config] Preferences loaded successfully.");
}

void saveConfiguration() {
  preferences.begin("dispenser", false);
  preferences.putString("devId", config.deviceId);
  preferences.putString("wifiSSID", config.wifiSSID);
  preferences.putString("wifiPass", config.wifiPass);
  preferences.putString("apiUrl", config.apiBaseUrl);
  preferences.putString("mqttServer", config.mqttServer);
  preferences.putString("ownerPhone", config.ownerPhone);
  preferences.putFloat("price", config.pricePerLitre);
  preferences.putFloat("flowRate", config.flowRateLps);
  preferences.putFloat("lcScale", config.loadCellScale);
  preferences.putFloat("tankCap", config.tankCapacity);
  preferences.putFloat("remVol", config.remainingVolume);
  preferences.end();
  Serial.println("[Config] Preferences saved.");
}

void displayMessage(const String& line1, const String& line2) {
  lcd.clear();
  lcd.setCursor(0, 0);
  lcd.print(line1.substring(0, 16));
  lcd.setCursor(0, 1);
  lcd.print(line2.substring(0, 16));
}

// ==========================================
// SIM800L GSM & SMS SERVICES
// ==========================================

void sendATCommand(const char* cmd, const char* expected, uint32_t timeoutMs) {
  simSerial.println(cmd);
  uint32_t t = millis();
  String response = "";
  while (millis() - t < timeoutMs) {
    while (simSerial.available()) {
      char c = simSerial.read();
      response += c;
    }
    if (expected != NULL && response.indexOf(expected) != -1) {
      break;
    }
  }
}

void sendSMS(const String& recipient, const String& message) {
  Serial.println("[SMS] Sending SMS to " + recipient);
  simSerial.println("AT+CMGF=1"); // Text mode
  delay(200);
  simSerial.print("AT+CMGS=\"");
  simSerial.print(recipient);
  simSerial.println("\"");
  delay(200);
  simSerial.print(message);
  delay(200);
  simSerial.write(26); // Ctrl+Z
  delay(1000);
}

void initSIM800L() {
  pinMode(PIN_SIM_RESET, OUTPUT);
  digitalWrite(PIN_SIM_RESET, HIGH);
  delay(100);
  simSerial.begin(9600, SERIAL_8N1, PIN_SIM_RX, PIN_SIM_TX);
  delay(1000);
  
  sendATCommand("AT", "OK", 1000);
  sendATCommand("AT+CMGF=1", "OK", 1000); // SMS Text mode
  sendATCommand("AT+CGATT=1", "OK", 3000); // Attach to GPRS
}

// ==========================================
// NETWORK & MQTT SERVICES
// ==========================================

void connectWiFi() {
  if (WiFi.status() == WL_CONNECTED) {
    isWifiConnected = true;
    return;
  }
  Serial.print("[WiFi] Connecting to: ");
  Serial.println(config.wifiSSID);
  WiFi.mode(WIFI_STA);
  WiFi.begin(config.wifiSSID, config.wifiPass);
  
  int attempts = 0;
  while (WiFi.status() != WL_CONNECTED && attempts < 10) {
    delay(500);
    Serial.print(".");
    attempts++;
  }
  
  if (WiFi.status() == WL_CONNECTED) {
    isWifiConnected = true;
    Serial.println("\n[WiFi] Connected! IP: " + WiFi.localIP().toString());
  } else {
    isWifiConnected = false;
    Serial.println("\n[WiFi] Connection failed. Will attempt failover.");
  }
}

void mqttCallback(char* topic, byte* payload, unsigned int length) {
  String message = "";
  for (unsigned int i = 0; i < length; i++) {
    message += (char)payload[i];
  }
  Serial.println("[MQTT] Message arrived on topic [" + String(topic) + "]: " + message);

  StaticJsonDocument<512> doc;
  DeserializationError error = deserializeJson(doc, message);
  if (error) {
    Serial.print("[MQTT] JSON parse failed: ");
    Serial.println(error.c_str());
    return;
  }

  String cmd = doc["command"] | doc["status"] | "";
  if (cmd == "PAYMENT_SUCCESS" || doc["event"] == "PAYMENT_SUCCESS") {
    String txId = doc["transactionId"] | "";
    if (currentState == STATE_PAYMENT_PENDING) {
      isPaymentApproved = true;
      currentTxId = txId;
      Serial.println("[Payment] M-Pesa Payment Confirmed!");
    }
  } else if (cmd == "UPDATE_PRICE") {
    float newPrice = doc["price"] | config.pricePerLitre;
    config.pricePerLitre = newPrice;
    saveConfiguration();
    Serial.println("[MQTT] Price updated to: KES " + String(newPrice));
  } else if (cmd == "REBOOT") {
    ESP.restart();
  }
}

void connectMQTT() {
  if (mqttClient.connected() || !isWifiConnected) return;
  
  mqttClient.setServer(config.mqttServer, config.mqttPort);
  mqttClient.setCallback(mqttCallback);
  
  String clientId = "ESP32Dispenser-" + String(config.deviceId);
  if (mqttClient.connect(clientId.c_str())) {
    Serial.println("[MQTT] Connected to broker.");
    String topicPayment = "devices/" + String(config.deviceId) + "/payment";
    String topicCmd     = "devices/" + String(config.deviceId) + "/commands";
    String topicConfig  = "devices/" + String(config.deviceId) + "/config";
    
    mqttClient.subscribe(topicPayment.c_str());
    mqttClient.subscribe(topicCmd.c_str());
    mqttClient.subscribe(topicConfig.c_str());

    Serial.println(topicPayment);
  }
}

// REST Client Helper
bool sendSTKPushRequest(const String& phone, float litres, float amount) {
  if (!isWifiConnected) {
    Serial.println("[REST] No Wi-Fi. STK Push requires active connection.");
    return false;
  }

  HTTPClient http;
  String url = String(config.apiBaseUrl) + "/payments/stk";
  http.begin(url);
  http.addHeader("Content-Type", "application/json");

  StaticJsonDocument<256> doc;
  doc["deviceId"] = config.deviceId;
  doc["phone"] = phone;
  doc["amount"] = amount;
  doc["litres"] = litres;

  String jsonBody;
  serializeJson(doc, jsonBody);

  int httpCode = http.POST(jsonBody);
  Serial.printf("[REST] STK Push Response code: %d\n", httpCode);

  bool success = false;
  if (httpCode == 200 || httpCode == 201) {
    String payload = http.getString();
    StaticJsonDocument<256> respDoc;
    deserializeJson(respDoc, payload);
    currentTxId = respDoc["transactionId"] | "";
    success = true;
  }
  http.end();
  return success;
}

bool uploadTransactionRecord(float purchasedVol, float dispensedVol, float remainingVol, float confidence) {
  if (!isWifiConnected) return false;

  HTTPClient http;
  String url = String(config.apiBaseUrl) + "/transactions";
  http.begin(url);
  http.addHeader("Content-Type", "application/json");

  StaticJsonDocument<256> doc;
  doc["deviceId"] = config.deviceId;
  doc["transactionId"] = currentTxId;
  doc["amountPaid"] = calculatedPrice;
  doc["pricePerLitre"] = config.pricePerLitre;
  doc["purchasedVolume"] = purchasedVol;
  doc["dispensedVolume"] = dispensedVol;
  doc["remainingVolume"] = remainingVol;
  doc["confidence"] = confidence;

  String jsonBody;
  serializeJson(doc, jsonBody);

  int httpCode = http.POST(jsonBody);
  http.end();
  return (httpCode == 200 || httpCode == 201);
}

// ==========================================
// ARDUINO SETUP & MAIN LOOP
// ==========================================

void setup() {
  Serial.begin(115200);
  Serial.println("\n--- Smart Liquid Dispensing System Booting ---");

  pinMode(PIN_RELAY, OUTPUT);
  pinMode(PIN_BUZZER, OUTPUT);
  pinMode(PIN_LED_STATUS, OUTPUT);
  setPump(false);
  setStatusLed(false);

  // Initialize LCD
  Wire.begin(PIN_LCD_SDA, PIN_LCD_SCL);
  lcd.init();
  lcd.backlight();
  displayMessage("Smart Dispenser", "Initializing...");

  // Load persistent settings
  loadConfiguration();

  // Initialize HX711 Load Cell
  scale.begin(PIN_HX711_DT, PIN_HX711_SCK);
  scale.set_scale(config.loadCellScale);
  scale.tare();

  // Initialize GSM & Networking
  initSIM800L();
  connectWiFi();
  connectMQTT();

  delay(1500);
  currentState = STATE_READY;
  displayMessage("Ready", "Press #");
  setStatusLed(true);
  beep(100);
}

void loop() {
  // Maintain MQTT connection
  if (isWifiConnected) {
    if (!mqttClient.connected()) {
      connectMQTT();
    }
    mqttClient.loop();
  }

  // Periodic network monitoring
  if (millis() - lastNetworkCheck > 10000) {
    lastNetworkCheck = millis();
    if (WiFi.status() != WL_CONNECTED) {
      isWifiConnected = false;
      connectWiFi();
    }
  }

  // Read keypad
  char key = keypad.getKey();

if (key != NO_KEY) {
    Serial.print("KEY = ");
    Serial.println(key);
    beep(40);
}

  // State Machine logic
  switch (currentState) {

    case STATE_READY:
      if (key == '#') {
        inputBuffer = "";
        currentState = STATE_ENTER_VOLUME;
        displayMessage("Enter Litres:", "0.00");
      }
      break;

    case STATE_ENTER_VOLUME:
      if (key >= '0' && key <= '9') {
        inputBuffer += key;
        displayMessage("Enter Litres:", inputBuffer + " L");
      } else if (key == '*' && inputBuffer.length() > 0) {
        // Backspace or Decimal Point
        if (inputBuffer.indexOf('.') == -1) {
          inputBuffer += '.';
        } else {
          inputBuffer.remove(inputBuffer.length() - 1);
        }
        displayMessage("Enter Litres:", inputBuffer + " L");
      } else if (key == '#' && inputBuffer.length() > 0) {
        targetVolume = inputBuffer.toFloat();
        if (targetVolume > 0 && targetVolume <= 20.0) {
          calculatedPrice = targetVolume * config.pricePerLitre;
          currentState = STATE_CALCULATE_PRICE;
        } else {
          displayMessage("Invalid Vol", "Max 20 Litres");
          delay(1500);
          displayMessage("Enter Litres:", "0.00");
          inputBuffer = "";
        }
      }
      break;

    case STATE_CALCULATE_PRICE:
      displayMessage("KES " + String(calculatedPrice, 2), "Phone:");
      inputBuffer = "";
      currentState = STATE_ENTER_PHONE;
      break;

    case STATE_ENTER_PHONE:
      if (key >= '0' && key <= '9') {
        inputBuffer += key;
        displayMessage("KES " + String(calculatedPrice, 0), "Ph: " + inputBuffer);
      } else if (key == '*' && inputBuffer.length() > 0) {
        inputBuffer.remove(inputBuffer.length() - 1);
        displayMessage("KES " + String(calculatedPrice, 0), "Ph: " + inputBuffer);
      } else if (key == '#' && inputBuffer.length() >= 10) {
        customerPhone = inputBuffer;
        displayMessage("Sending STK...", "Please wait");
        
        bool sent = sendSTKPushRequest(customerPhone, targetVolume, calculatedPrice);
        if (sent) {
          displayMessage("Waiting Payment", "Check your phone");
          paymentWaitStartTime = millis();
          isPaymentApproved = false;
          currentState = STATE_PAYMENT_PENDING;
        } else {
          displayMessage("Payment Fail", "Network Error");
          delay(2000);
          currentState = STATE_READY;
          displayMessage("Ready", "Press #");
        }
      }
      break;

    case STATE_PAYMENT_PENDING:
      // Check for MQTT approval or timeout
      if (isPaymentApproved) {
        currentState = STATE_PAYMENT_SUCCESS;
      } else if (millis() - paymentWaitStartTime > PAYMENT_TIMEOUT_MS) {
        displayMessage("Payment Timeout", "Transaction Cancelled");
        beep(300);
        delay(2000);
        currentState = STATE_READY;
        displayMessage("Ready", "Press #");
      }
      break;

    case STATE_PAYMENT_SUCCESS:
      displayMessage("Payment OK", "Press 1 to Start");
      dispensedVolume = 0.0;
      totalPumpRunTimeMs = 0;
      startWeightGrams = scale.get_units(5);
      currentState = STATE_READY_TO_DISPENSE;
      Serial.println(key);
      break;

    case STATE_READY_TO_DISPENSE:
    Serial.println(key);
      if (key == '1') {
        setPump(true);
        pumpStartTime = millis();
        currentState = STATE_DISPENSING;
      }
      break;

    case STATE_DISPENSING:
      {
        unsigned long currentRun = millis() - pumpStartTime;
        float currentSessionDispensed = ((float)(totalPumpRunTimeMs + currentRun) / 1000.0) * config.flowRateLps;
        dispensedVolume = currentSessionDispensed;

        displayMessage("Dispensing...", String(dispensedVolume, 2) + "/" + String(targetVolume, 2) + " L");

        if (dispensedVolume >= targetVolume) {
          totalPumpRunTimeMs += currentRun;
          setPump(false);
          beep(200);
          currentState = STATE_FINISHED;
        } else if (key == 'B') { // Pause
          totalPumpRunTimeMs += currentRun;
          setPump(false);
          currentState = STATE_PAUSED;
          displayMessage("Paused", "Press A:Resume D:End");
        } else if (key == 'D') { // End Early
          totalPumpRunTimeMs += currentRun;
          setPump(false);
          currentState = STATE_FINISHED;
        }
      }
      break;

    case STATE_PAUSED:
      if (key == 'A') {
        setPump(true);
        pumpStartTime = millis();
        currentState = STATE_DISPENSING;
      } else if (key == 'D') {
        currentState = STATE_FINISHED;
      }
      break;

    case STATE_FINISHED:
      endWeightGrams = scale.get_units(5);
      // Calculate confidence using weight delta vs expected volume
      {
        float expectedDispensedGrams = dispensedVolume * 1000.0; // Assuming 1L ~ 1000g
        float actualWeightDelta = abs(startWeightGrams - endWeightGrams);
        float confidence = 100.0;
        if (expectedDispensedGrams > 0) {
          confidence = 100.0 - (abs(actualWeightDelta - expectedDispensedGrams) / expectedDispensedGrams * 100.0);
          if (confidence < 0) confidence = 0;
        }

        // Update tank remaining volume
        config.remainingVolume -= dispensedVolume;
        if (config.remainingVolume < 0) config.remainingVolume = 0;
        saveConfiguration();

        displayMessage("Dispensed: " + String(dispensedVolume, 2) + "L", "Thank You!");
        beep(150);
        delay(2000);

        // Upload transaction to REST API
        uploadTransactionRecord(targetVolume, dispensedVolume, config.remainingVolume, confidence);

        // Send SMS to Owner
        String smsMsg = "Sale Completed\nPaid: KES " + String(calculatedPrice, 0) +
                        "\nPurchased: " + String(targetVolume, 2) + " L" +
                        "\nDispensed: " + String(dispensedVolume, 2) + " L" +
                        "\nRemaining Tank: " + String(config.remainingVolume, 1) + " L";
        sendSMS(config.ownerPhone, smsMsg);

        // Low tank warning check
        if (config.remainingVolume <= config.lowStockThreshold) {
          String lowMsg = "Warning\nRemaining Tank Low: " + String(config.remainingVolume, 1) + " L";
          sendSMS(config.ownerPhone, lowMsg);
        }

        currentState = STATE_READY;
        displayMessage("Ready", "Press #");
      }
      break;

    default:
      currentState = STATE_READY;
      break;
  }
}
