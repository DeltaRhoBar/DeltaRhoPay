package handlers

import (
	"bytes"
	"deltapay/internal/models"
	"deltapay/internal/services"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// senderURL reads SENDER_URL once, on first use (after main has loaded .env).
var senderURL = sync.OnceValue(func() string {
	if u := os.Getenv("SENDER_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "http://host.containers.internal:4242"
})

type InvoiceHandler struct {
	db services.Database
}

type invoiceData struct {
	Message string
	Ids []int
}

type message struct {
	Number  string `json:"number"`
	Message string `json:"message"`
}

func NewInvoiceHandler(db services.Database) *InvoiceHandler {
	h := &InvoiceHandler{db: db}	
	return h
}

func (h *InvoiceHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var invoiceData invoiceData 
	if err := json.NewDecoder(r.Body).Decode(&invoiceData); err != nil {
		log.Println(err)
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	if len(invoiceData.Ids) == 0 {
		http.Error(w, "No resident selected to send an invoice to", http.StatusBadRequest)
		return
	}

	err := h.db.SetMessage(invoiceData.Message)
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	messages := []message{}
	for _, id := range invoiceData.Ids {
		messageData, err := h.db.GetDebt(id);
		if err != nil {
			log.Println(err)
			continue
		}
		messages = append(
			messages,
			message{
				Number: messageData.Telephone,
				Message: strings.NewReplacer(
					"{name}", strings.Split(messageData.Name, " ")[0],
					"{amount}", fmt.Sprintf("%.2f", float32(messageData.Amount) / 100),
					).Replace(invoiceData.Message),
			},
			)
	}

	if len(messages) == 0 {
		http.Error(w, "None of the selected residents has an open debt from before the last checkout", http.StatusBadRequest)
		return
	}

	submitJob(w, messages)
}

// MessageHandler sends a custom (non-invoice) text to the selected residents.
type MessageHandler struct {
	db services.Database
}

func NewMessageHandler(db services.Database) *MessageHandler {
	return &MessageHandler{db: db}
}

func (h *MessageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var data invoiceData
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(data.Ids) == 0 {
		http.Error(w, "No resident selected to send a message to", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(data.Message) == "" {
		http.Error(w, "Message is empty", http.StatusBadRequest)
		return
	}

	residents, err := h.db.GetAllResidents()
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	byId := make(map[int]models.Resident, len(residents))
	for _, res := range residents {
		byId[res.Id] = res
	}

	messages := []message{}
	for _, id := range data.Ids {
		res, ok := byId[id]
		if !ok {
			continue
		}
		messages = append(messages, message{
			Number:  res.Telephone,
			Message: strings.ReplaceAll(data.Message, "{name}", strings.Split(res.Name, " ")[0]),
		})
	}
	if len(messages) == 0 {
		http.Error(w, "None of the selected residents exist", http.StatusBadRequest)
		return
	}

	submitJob(w, messages)
}

// submitJob hands the messages to the sender and waits for the WhatsApp login QR code.
func submitJob(w http.ResponseWriter, messages []message) {
	jsonData, err := json.Marshal(messages)
	if err != nil {
		panic(err)
	}

	url := senderURL() + "/jobs"
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusAccepted {
		log.Printf("sender rejected job: %d %s", resp.StatusCode, body)
		http.Error(w, fmt.Sprintf("Sender rejected job (%d): %s", resp.StatusCode, body), http.StatusBadGateway)
		return
	}

	type JobResponse struct {
		JobID string `json:"jobId"`
	}

	var job JobResponse
	if err := json.Unmarshal(body, &job); err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	type Job struct {
		LoginQRCode string `json:"loginQrCode"`
	}

	type NextJobResponse struct {
		ID  string `json:"id"`
		Job Job    `json:"job"`
	}

	var nextJob NextJobResponse

	for {
		time.Sleep(500 * time.Millisecond)
		client := &http.Client{}
		url = fmt.Sprintf("%s/jobs/%s", senderURL(), job.JobID)
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		resp, err = client.Do(req)
		if err != nil {
			http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		defer resp.Body.Close()
		body, _ = io.ReadAll(resp.Body)
		if err := json.Unmarshal(body, &nextJob); err != nil {
			http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if nextJob.Job.LoginQRCode != "" {
			break
		}
	}
	response := map[string]any{
		"qr":    nextJob.Job.LoginQRCode,
		"jobId": job.JobID,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// InvoiceJobsHandler proxies the sender's job list (the browser can't reach the sender directly).
type InvoiceJobsHandler struct{}

func NewInvoiceJobsHandler() *InvoiceJobsHandler {
	return &InvoiceJobsHandler{}
}

func (h *InvoiceJobsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(senderURL() + "/jobs")
	if err != nil {
		http.Error(w, "Sender unreachable: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}
