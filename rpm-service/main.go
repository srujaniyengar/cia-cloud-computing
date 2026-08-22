package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"
)

// what we get from the wearable
type VitalsReading struct {
	PatientID   string  `json:"patient_id"`
	HeartRate   float64 `json:"heart_rate"`
	BPSystolic  float64 `json:"bp_systolic"`
	BPDiastolic float64 `json:"bp_diastolic"`
	SpO2        float64 `json:"spo2"`
	TempC       float64 `json:"temperature"`
	Timestamp   string  `json:"timestamp"`
}

// keeping this one a little different on purpose, matches how the csv from
// the professor's sample data is laid out
type AlertRecord struct {
	Patient_ID string `json:"patient_id"`
	Reason     string `json:"reason"`
	Timestamp  string `json:"timestamp"`
}

var (
	mu           sync.Mutex
	latestByPid  = make(map[string]VitalsReading)
	alertHistory = []AlertRecord{}
)

// thresholds, loaded once at startup from env (configmap in k8s)
var (
	hrHigh     float64
	hrLow      float64
	spo2Low    float64
	tempHighC  float64
	bpSysHigh  float64
	bpSysLow   float64
)

func envFloat(key string, fallback float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		log.Printf("bad value for %s, using default", key)
		return fallback
	}
	return f
}

func loadThresholds() {
	hrHigh = envFloat("HR_HIGH", 120)
	hrLow = envFloat("HR_LOW", 50)
	spo2Low = envFloat("SPO2_LOW", 92)
	tempHighC = envFloat("TEMP_HIGH", 38.5)
	bpSysHigh = envFloat("BP_SYS_HIGH", 140)
	bpSysLow = envFloat("BP_SYS_LOW", 90)
}

// check if reading is out of range, return list of reasons (empty if fine)
func checkVitals(rd VitalsReading) []string {
	reasons := []string{}

	if rd.HeartRate > hrHigh || rd.HeartRate < hrLow {
		reasons = append(reasons, fmt.Sprintf("heart rate out of range (%.0f bpm)", rd.HeartRate))
	}
	if rd.SpO2 < spo2Low {
		reasons = append(reasons, fmt.Sprintf("spo2 low (%.0f%%)", rd.SpO2))
	}
	if rd.TempC > tempHighC {
		reasons = append(reasons, fmt.Sprintf("temp high (%.1fC)", rd.TempC))
	}
	if rd.BPSystolic > bpSysHigh || rd.BPSystolic < bpSysLow {
		reasons = append(reasons, fmt.Sprintf("bp systolic out of range (%.0f)", rd.BPSystolic))
	}
	// bp diastolic - not checking this one for now
	// todo: add diastolic thresholds too probably

	return reasons
}

func postVitals(w http.ResponseWriter, r *http.Request) {
	var rd VitalsReading
	if err := json.NewDecoder(r.Body).Decode(&rd); err != nil {
		http.Error(w, "bad json body", http.StatusBadRequest)
		return
	}
	if rd.PatientID == "" {
		http.Error(w, "patient_id is required", http.StatusBadRequest)
		return
	}
	if rd.Timestamp == "" {
		rd.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	mu.Lock()
	latestByPid[rd.PatientID] = rd
	reasons := checkVitals(rd)
	for _, reason := range reasons {
		alertHistory = append(alertHistory, AlertRecord{
			Patient_ID: rd.PatientID,
			Reason:     reason,
			Timestamp:  rd.Timestamp,
		})
	}
	isAlert := len(reasons) > 0
	mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{
		"status":  "stored",
		"alert":   isAlert,
		"reasons": reasons,
	})
}

func getLatest(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("patient_id")

	mu.Lock()
	rd, ok := latestByPid[pid]
	mu.Unlock()

	if !ok {
		http.Error(w, "no readings yet for this patient", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rd)
}

func getAlerts(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	defer mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(alertHistory)
}

func healthCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

// server rendered dashboard, refreshes itself with a meta tag
// not pretty but does the job for the demo
var dashboardTmpl = template.Must(template.New("dash").Parse(`<!DOCTYPE html>
<html>
<head>
	<meta charset="utf-8">
	<meta http-equiv="refresh" content="5">
	<title>RPM Dashboard</title>
	<style>
		body { font-family: Arial, sans-serif; margin: 20px; background: #f4f4f4; }
		h1 { font-size: 22px; }
		table { border-collapse: collapse; width: 100%; background: white; margin-bottom: 30px; }
		th, td { border: 1px solid #ccc; padding: 6px 10px; text-align: left; font-size: 14px; }
		th { background: #ddd; }
		.alertrow { background: #ffdcdc; }
		.small { color: #666; font-size: 12px; }
	</style>
</head>
<body>
	<h1>Remote Patient Monitoring - Dashboard</h1>
	<p class="small">auto refreshes every 5s. {{.Now}}</p>

	<h2>Latest Vitals</h2>
	<table>
		<tr>
			<th>Patient</th><th>HR</th><th>BP</th><th>SpO2</th><th>Temp C</th><th>Time</th>
		</tr>
		{{range .Vitals}}
		<tr>
			<td>{{.PatientID}}</td>
			<td>{{.HeartRate}}</td>
			<td>{{.BPSystolic}}/{{.BPDiastolic}}</td>
			<td>{{.SpO2}}</td>
			<td>{{.TempC}}</td>
			<td>{{.Timestamp}}</td>
		</tr>
		{{else}}
		<tr><td colspan="6">no readings yet</td></tr>
		{{end}}
	</table>

	<h2>Alerts ({{len .Alerts}})</h2>
	<table>
		<tr><th>Patient</th><th>Reason</th><th>Time</th></tr>
		{{range .Alerts}}
		<tr class="alertrow">
			<td>{{.Patient_ID}}</td>
			<td>{{.Reason}}</td>
			<td>{{.Timestamp}}</td>
		</tr>
		{{else}}
		<tr><td colspan="3">no alerts yet</td></tr>
		{{end}}
	</table>
</body>
</html>
`))

func dashboard(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	vitalsList := make([]VitalsReading, 0, len(latestByPid))
	for _, v := range latestByPid {
		vitalsList = append(vitalsList, v)
	}
	// most recent alerts first
	alertsCopy := make([]AlertRecord, len(alertHistory))
	copy(alertsCopy, alertHistory)
	mu.Unlock()

	sort.Slice(vitalsList, func(i, j int) bool {
		return vitalsList[i].PatientID < vitalsList[j].PatientID
	})
	for i, j := 0, len(alertsCopy)-1; i < j; i, j = i+1, j-1 {
		alertsCopy[i], alertsCopy[j] = alertsCopy[j], alertsCopy[i]
	}

	data := struct {
		Vitals []VitalsReading
		Alerts []AlertRecord
		Now    string
	}{
		Vitals: vitalsList,
		Alerts: alertsCopy,
		Now:    time.Now().UTC().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "text/html")
	dashboardTmpl.Execute(w, data)
}

func main() {
	loadThresholds()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /vitals", postVitals)
	mux.HandleFunc("GET /vitals/{patient_id}/latest", getLatest)
	mux.HandleFunc("GET /alerts", getAlerts)
	mux.HandleFunc("GET /health", healthCheck)
	mux.HandleFunc("GET /", dashboard)

	log.Printf("rpm-service listening on :%s", port)
	log.Printf("thresholds - hr: %.0f-%.0f, spo2 min: %.0f, temp max: %.1f, bp sys: %.0f-%.0f",
		hrLow, hrHigh, spo2Low, tempHighC, bpSysLow, bpSysHigh)

	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}
