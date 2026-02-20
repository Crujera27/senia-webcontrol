package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"swc/internal/database"
	"swc/internal/models"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all origins for now
	},
}

type wsClient struct {
	conn     *websocket.Conn
	send     chan []byte
	hub      *incidentHub
	lastSent time.Time
}

type wsResponse struct {
	Incidents []*models.BlockIncident  `json:"incidents"`
	Stats     *database.DashboardStats `json:"stats,omitempty"`
}

type incidentHub struct {
	clients    map[*wsClient]bool
	broadcast  chan *wsResponse
	register   chan *wsClient
	unregister chan *wsClient
	repo       interface {
		GetLatestBlockIncidents(ctx context.Context, limit int) ([]*models.BlockIncident, error)
		GetDashboardStats(ctx context.Context) (*database.DashboardStats, error)
	}
	mu sync.RWMutex
}

var hub *incidentHub

type teacherIncidentClient struct {
	classroom int
	conn      *websocket.Conn
}

type teacherIncidentHub struct {
	clients    map[*teacherIncidentClient]bool
	register   chan *teacherIncidentClient
	unregister chan *teacherIncidentClient
	broadcast  chan *teacherIncidentData
	mu         sync.RWMutex
}

type teacherIncidentData struct {
	classroom int
	incident  *models.BlockIncident
}

var teacherHub *teacherIncidentHub

func InitTeacherIncidentHub() {
	teacherHub = &teacherIncidentHub{
		clients:    make(map[*teacherIncidentClient]bool),
		register:   make(chan *teacherIncidentClient),
		unregister: make(chan *teacherIncidentClient),
		broadcast:  make(chan *teacherIncidentData, 256),
	}
	go teacherHub.run()
}

func NotifyTeacherIncident(classroom int, incident *models.BlockIncident) {
	if teacherHub == nil {
		log.Printf("TeacherIncidentHub is nil, cannot notify")
		return
	}
	log.Printf("NotifyTeacherIncident: classroom %d, domain %s", classroom, incident.Hostname)
	select {
	case teacherHub.broadcast <- &teacherIncidentData{classroom: classroom, incident: incident}:
		log.Printf("Queued incident notification for classroom %d", classroom)
	default:
		log.Printf("TeacherIncidentHub broadcast channel full, skipping incident")
	}
}

func (h *teacherIncidentHub) run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
			log.Printf("Teacher incident client registered for classroom %d, total: %d", client.classroom, len(h.clients))

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				client.conn.Close()
			}
			h.mu.Unlock()
			log.Printf("Teacher incident client unregistered, total: %d", len(h.clients))

		case data := <-h.broadcast:
			h.mu.RLock()
			log.Printf("Broadcasting incident to classroom %d, connected clients: %d", data.classroom, len(h.clients))
			sent := 0
			for client := range h.clients {
				if client.classroom == data.classroom {
					sent++
					incidentData := map[string]interface{}{
						"id":        data.incident.BlockID,
						"hostname":  data.incident.RunnerHostname, // Computer hostname
						"domain":    data.incident.Hostname,       // Blocked domain
						"timestamp": data.incident.BlockedAt.Unix() * 1000,
						"ip":        data.incident.ClientIP,
						"users":     data.incident.ActiveUsers,
					}
					if err := client.conn.WriteJSON(incidentData); err != nil {
						log.Printf("Failed to send incident to client: %v", err)
						// Connection error, mark for removal
						go func(c *teacherIncidentClient) {
							h.unregister <- c
						}(client)
					} else {
						log.Printf("Sent incident to classroom %d client", client.classroom)
					}
				}
			}
			h.mu.RUnlock()
			if sent == 0 {
				log.Printf("No clients connected for classroom %d", data.classroom)
			}
		}
	}
}

func InitIncidentHub(repo interface {
	GetLatestBlockIncidents(ctx context.Context, limit int) ([]*models.BlockIncident, error)
	GetDashboardStats(ctx context.Context) (*database.DashboardStats, error)
}) {
	hub = &incidentHub{
		clients:    make(map[*wsClient]bool),
		broadcast:  make(chan *wsResponse, 256),
		register:   make(chan *wsClient),
		unregister: make(chan *wsClient),
		repo:       repo,
	}
	go hub.run()
	go hub.fetchIncidents()
}

func NotifyNewIncident() {
	if hub == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	incidents, err := hub.repo.GetLatestBlockIncidents(ctx, 10)
	if err != nil {
		log.Printf("Failed to fetch incidents for notification: %v", err)
		return
	}

	stats, err := hub.repo.GetDashboardStats(ctx)
	if err != nil {
		log.Printf("Failed to fetch stats for notification: %v", err)
	}

	select {
	case hub.broadcast <- &wsResponse{Incidents: incidents, Stats: stats}:
	default:
		// Channel full, will be picked up by next scheduled fetch
	}
}

func (h *incidentHub) run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
			log.Printf("WebSocket client connected, total clients: %d", len(h.clients))

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
			h.mu.Unlock()
			log.Printf("WebSocket client disconnected, total clients: %d", len(h.clients))

		case response := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				select {
				case client.send <- mustMarshal(response):
				default:
					close(client.send)
					delete(h.clients, client)
				}
			}
			h.mu.RUnlock()
		}
	}
}

func (h *incidentHub) fetchIncidents() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		h.mu.RLock()
		clientCount := len(h.clients)
		h.mu.RUnlock()

		if clientCount == 0 {
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		incidents, err := h.repo.GetLatestBlockIncidents(ctx, 10)
		if err != nil {
			log.Printf("Failed to fetch incidents for WebSocket: %v", err)
			cancel()
			continue
		}

		stats, err := h.repo.GetDashboardStats(ctx)
		if err != nil {
			log.Printf("Failed to fetch stats for WebSocket: %v", err)
		}
		cancel()

		select {
		case h.broadcast <- &wsResponse{Incidents: incidents, Stats: stats}:
		default:
			// Broadcast channel full, skip this update
		}
	}
}

func (c *wsClient) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("WebSocket error: %v", err)
			}
			break
		}
	}
}

func (c *wsClient) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (h *Handler) IncidentsWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}

	client := &wsClient{
		conn: conn,
		send: make(chan []byte, 256),
		hub:  hub,
	}

	hub.register <- client

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	incidents, err := h.repo.GetLatestBlockIncidents(ctx, 10)
	stats, statsErr := h.repo.GetDashboardStats(ctx)
	cancel()

	if err == nil {
		response := &wsResponse{Incidents: incidents}
		if statsErr == nil {
			response.Stats = stats
		}
		select {
		case client.send <- mustMarshal(response):
		default:
		}
	}

	go client.writePump()
	go client.readPump()
}

// TeacherIncidentsWebSocket handles WebSocket connections for the teacher panel
// No auth required - validates by classroom number parameter
func (h *Handler) TeacherIncidentsWebSocket(w http.ResponseWriter, r *http.Request) {
	classroomStr := r.URL.Query().Get("classroom")
	if classroomStr == "" {
		http.Error(w, "Missing classroom parameter", http.StatusBadRequest)
		return
	}

	// Parse classroom number
	var classroom int
	if _, err := fmt.Sscanf(classroomStr, "%d", &classroom); err != nil {
		http.Error(w, "Invalid classroom parameter", http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade error: %v", err)
		return
	}
	defer conn.Close()

	log.Printf("Teacher WebSocket connected for classroom %d", classroom)

	// Extract teacher IP to update session
	clientIP := r.RemoteAddr
	if colon := strings.LastIndex(clientIP, ":"); colon != -1 {
		clientIP = clientIP[:colon]
	}

	// Update the teacher session with the active WebSocket connection
	// This allows the server to check if the teacher is still connected
	UpdateTeacherSessionConnection(classroom, clientIP, conn)

	// Register with teacher hub
	client := &teacherIncidentClient{
		classroom: classroom,
		conn:      conn,
	}
	teacherHub.register <- client

	// Keep connection open, listen for close
	go func() {
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				teacherHub.unregister <- client
				// Clear the WebSocket connection from the teacher session when it closes
				ClearTeacherSessionConnection(classroom)
				return
			}
		}
	}()

	// Send initial recent incidents
	// DISABLED: Initial incidents are already loaded in the template
	// Only live incidents will be sent through the hub
	/*
		ctx := context.Background()
		incidents, err := h.repo.GetLatestBlockIncidents(ctx, 20)
		if err == nil {
			teacherNetworkPrefix := getTeacherNetworkPrefix()
			classroomPattern := teacherNetworkPrefix + "." + classroomStr + "."

			for _, incident := range incidents {
				if !stringContains(incident.ClientIP, classroomPattern) {
					continue
				}

				incidentData := map[string]interface{}{
					"id":        incident.BlockID,
					"hostname":  incident.RunnerHostname, // Computer hostname
					"domain":    incident.Hostname,       // Blocked domain
					"timestamp": incident.BlockedAt.Unix() * 1000,
					"time":      incident.BlockedAt.Format("15:04:05"),
					"ip":        incident.ClientIP,
					"initial":   true, // Flag to indicate this is historical data
				}

				if err := conn.WriteJSON(incidentData); err != nil {
					teacherHub.unregister <- client
					return
				}
			}
		}
	*/

	// Keep the function alive
	<-r.Context().Done()
	teacherHub.unregister <- client
}

func mustMarshal(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("JSON marshal error: %v", err)
		return []byte("[]")
	}
	return data
}

func stringContains(s, substr string) bool {
	for i := 0; i < len(s)-len(substr)+1; i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
