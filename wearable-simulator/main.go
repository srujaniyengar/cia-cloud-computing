package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"time"
)

type VitalsReading struct {
	PatientID   string  `json:"patient_id"`
	HeartRate   float64 `json:"heart_rate"`
	BPSystolic  float64 `json:"bp_systolic"`
	BPDiastolic float64 `json:"bp_diastolic"`
	SpO2        float64 `json:"spo2"`
	Temperature float64 `json:"temperature"`
	Timestamp   string  `json:"timestamp"`
}

func envOr(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func envIntOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// fakes a reading, sometimes pushes it out of range on purpose so we
// actually get alerts to show up on the dashboard
func genReading(patientId string) VitalsReading {
	hrVal := 60 + rand.Intn(40) // normal-ish range 60-100
	spo2Val := 95 + rand.Intn(5)
	tempC := 36.5 + rand.Float64()*1.0
	bpSys := 110 + rand.Intn(20)
	bpDia := 70 + rand.Intn(15)

	// roughly 1 in 5 readings goes out of range to simulate an event
	if rand.Intn(5) == 0 {
		switch rand.Intn(4) {
		case 0:
			hrVal = 130 + rand.Intn(30) // too high
		case 1:
			spo2Val = 85 + rand.Intn(5) // too low
		case 2:
			tempC = 39.0 + rand.Float64()*1.5
		case 3:
			bpSys = 150 + rand.Intn(20)
		}
	}

	return VitalsReading{
		PatientID:   patientId,
		HeartRate:   float64(hrVal),
		BPSystolic:  float64(bpSys),
		BPDiastolic: float64(bpDia),
		SpO2:        float64(spo2Val),
		Temperature: tempC,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}
}

// pretends to be the wearable's own little alert screen, this is just
// logging locally, not the same thing as the server side alert check
func localAlertCheck(rd VitalsReading) {
	if rd.HeartRate > 120 || rd.HeartRate < 50 {
		fmt.Printf("ALERT - heart rate %.0f, notify patient\n", rd.HeartRate)
	}
	if rd.SpO2 < 92 {
		fmt.Printf("ALERT - spo2 %.0f, notify patient\n", rd.SpO2)
	}
	if rd.Temperature > 38.5 {
		fmt.Printf("ALERT - temp %.1fC, notify patient\n", rd.Temperature)
	}
	if rd.BPSystolic > 140 || rd.BPSystolic < 90 {
		fmt.Printf("ALERT - bp systolic %.0f, notify patient\n", rd.BPSystolic)
	}
}

func sendReading(url string, rd VitalsReading) error {
	body, err := json.Marshal(rd)
	if err != nil {
		return err
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func main() {
	serviceURL := envOr("RPM_SERVICE_URL", "http://localhost:8080")
	patientId := envOr("PATIENT_ID", "patient-001")
	intervalSec := envIntOr("INTERVAL_SECONDS", 5)

	postURL := serviceURL + "/vitals"

	log.Printf("wearable-simulator starting, patient=%s, posting to %s every %ds",
		patientId, postURL, intervalSec)

	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		rd := genReading(patientId)
		localAlertCheck(rd)

		if err := sendReading(postURL, rd); err != nil {
			log.Printf("failed to send reading: %v", err)
			continue
		}
		// fmt.Println("sent reading ok") // old debug line, leaving for now
	}
}
