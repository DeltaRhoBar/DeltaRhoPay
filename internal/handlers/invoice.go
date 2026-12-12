package handlers

import (
	"bytes"
	"context"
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

	submitJob(r.Context(), w, senderURL(), messages)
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

	submitJob(r.Context(), w, senderURL(), messages)
}

// senderClient bounds every single request to the sender.
var senderClient = &http.Client{Timeout: 10 * time.Second}

// How often and how long submitJob polls the sender for the login QR code.
var pollInterval, pollDeadline = 500 * time.Millisecond, 60 * time.Second

// submitJob hands the messages to the sender and waits for the WhatsApp login QR code.
// Responds {qr, jobId}; qr is empty if the job finished without a login or no QR came within
// pollDeadline (e.g. queued behind a job waiting for a scan) - the jobs list then shows its QR.
func submitJob(ctx context.Context, w http.ResponseWriter, base string, messages []message) {
	jsonData, err := json.Marshal(messages)
	if err != nil {
		panic(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/jobs", bytes.NewReader(jsonData))
	if err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := senderClient.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			http.Error(w, "Sender unreachable: "+err.Error(), http.StatusBadGateway)
		}
		return
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		log.Printf("sender rejected job: %d %s", resp.StatusCode, body)
		http.Error(w, fmt.Sprintf("Sender rejected job (%d): %s", resp.StatusCode, body), http.StatusBadGateway)
		return
	}

	var job struct {
		JobID string `json:"jobId"`
	}
	if err := json.Unmarshal(body, &job); err != nil {
		http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	var next struct {
		Job struct {
			Status      string `json:"status"`
			LoginQRCode string `json:"loginQrCode"`
			Error       string `json:"error"`
		} `json:"job"`
	}
	deadline := time.After(pollDeadline)
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
poll:
	for {
		select {
		case <-ctx.Done():
			return // client gave up, nobody to answer
		case <-deadline:
			break poll
		case <-tick.C:
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/jobs/"+job.JobID, nil)
		if err != nil {
			http.Error(w, "Internal Server Error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		resp, err := senderClient.Do(req)
		if err != nil {
			if ctx.Err() == nil {
				http.Error(w, "Sender unreachable: "+err.Error(), http.StatusBadGateway)
			}
			return
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			http.Error(w, fmt.Sprintf("Sender job lookup failed (%d): %s", resp.StatusCode, body), http.StatusBadGateway)
			return
		}
		if err := json.Unmarshal(body, &next); err != nil {
			http.Error(w, "Bad sender response: "+err.Error(), http.StatusBadGateway)
			return
		}
		if next.Job.LoginQRCode != "" || next.Job.Status == "success" {
			break
		}
		if next.Job.Status == "failed" || next.Job.Status == "cancelled" {
			http.Error(w, fmt.Sprintf("Sender job %s: %s", next.Job.Status, next.Job.Error), http.StatusBadGateway)
			return
		}
		// queued, running (browser still starting, QR not yet emitted) or loginRequired without QR: keep polling
	}
	response := map[string]any{
		"qr":    next.Job.LoginQRCode,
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
