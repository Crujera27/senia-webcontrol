package handlers

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// RunnerHub implementation
type runnerHub struct {
	clients    map[*runnerClient]bool
	register   chan *runnerClient
	unregister chan *runnerClient
	broadcast  chan *runnerUpdateMsg
	mu         sync.RWMutex
}

type runnerClient struct {
	hub         *runnerHub
	conn        *websocket.Conn
	send        chan []byte
	classroomID int
	hostname    string
}

type runnerUpdateMsg struct {
	classroomID int // 0 means all classrooms
	message     string
	excludeIP   string // IP to exclude from restart (e.g., teacher's IP)
}

var globalRunnerHub *runnerHub

func InitRunnerHub() {
	globalRunnerHub = &runnerHub{
		clients:    make(map[*runnerClient]bool),
		register:   make(chan *runnerClient),
		unregister: make(chan *runnerClient),
		broadcast:  make(chan *runnerUpdateMsg),
	}
	go globalRunnerHub.run()
}

func (h *runnerHub) run() {
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
			log.Printf("Runner registered: %s (Classroom: %d). Total runners: %d", client.hostname, client.classroomID, len(h.clients))

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
			h.mu.Unlock()
			log.Printf("Runner unregistered: %s. Total runners: %d", client.hostname, len(h.clients))

		case msg := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				// Send if broadcast to all (0) or matching classroom
				if msg.classroomID == 0 || client.classroomID == msg.classroomID {
					// For restart-browsers, include the excludeIP if specified
					msgToSend := msg.message
					if msg.message == "restart-browsers" && msg.excludeIP != "" {
						msgToSend = "restart-browsers:" + msg.excludeIP
					}

					select {
					case client.send <- []byte(msgToSend):
					default:
						close(client.send)
						delete(h.clients, client)
					}
				}
			}
			h.mu.RUnlock()
		}
	}
}

// NotifyRunnerUpdate sends an update signal to runners
// classroomID 0 means update ALL runners
func NotifyRunnerUpdate(classroomID int) {
	if globalRunnerHub == nil {
		return
	}

	msg := &runnerUpdateMsg{
		classroomID: classroomID,
		message:     "update",
	}

	select {
	case globalRunnerHub.broadcast <- msg:
		log.Printf("Queued update signal for classroom %d", classroomID)
	default:
		log.Printf("RunnerHub broadcast full, skipping update for classroom %d", classroomID)
	}
}

// NotifyRunnerRestartBrowsers sends a restart-browsers signal to runners
// classroomID 0 means restart browsers on ALL runners
// excludeIP (optional) is the teacher's IP to exclude from restart
func NotifyRunnerRestartBrowsers(classroomID int, excludeIP ...string) {
	if globalRunnerHub == nil {
		return
	}

	excludeIPStr := ""
	if len(excludeIP) > 0 {
		excludeIPStr = excludeIP[0]
	}

	msg := &runnerUpdateMsg{
		classroomID: classroomID,
		message:     "restart-browsers",
		excludeIP:   excludeIPStr,
	}

	select {
	case globalRunnerHub.broadcast <- msg:
		if excludeIPStr != "" {
			log.Printf("Queued restart-browsers signal for classroom %d (excluding IP %s)", classroomID, excludeIPStr)
		} else {
			log.Printf("Queued restart-browsers signal for classroom %d", classroomID)
		}
	default:
		log.Printf("RunnerHub broadcast full, skipping restart-browsers for classroom %d", classroomID)
	}
}

// Helper methods for client
func (c *runnerClient) readPump() {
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
				log.Printf("Runner WebSocket error: %v", err)
			}
			break
		}
	}
}

func (c *runnerClient) writePump() {
	ticker := time.NewTicker(20 * time.Second)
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

			w, err := c.conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			w.Write(message)

			if err := w.Close(); err != nil {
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

// Handler for WebSocket connection
func (h *Handler) RunnerWebSocket(w http.ResponseWriter, r *http.Request) {
	// TODO: Add authentication validation here if needed, or rely on internal network

	// Extract basic info from query or headers if available
	hostname := r.URL.Query().Get("hostname")
	var classroomID int

	// Look up runner by hostname to ensure correct classroom association
	if hostname != "" {
		runner, err := h.repo.GetRunnerByHostname(r.Context(), hostname)
		if err == nil && runner != nil {
			// Security Check: Validate Token
			token := r.URL.Query().Get("token")
			if token == "" || runner.Token != token {
				log.Printf("Runner WebSocket: unauthorized connection attempt for %s (invalid token)", hostname)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			classroomID = runner.ClassroomNumber
			log.Printf("Runner WebSocket: associated %s with classroom %d from DB", hostname, classroomID)
		} else {
			log.Printf("Runner WebSocket: failed to find runner by hostname %s: %v", hostname, err)
			http.Error(w, "Runner not found", http.StatusUnauthorized)
			return
		}
	} else {
		// Fallback or reject if strict mode
		// For now, if no hostname provided, we might want to reject.
		log.Printf("Runner WebSocket: no hostname provided")
		http.Error(w, "Hostname required", http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("Runner WebSocket upgrade error: %v", err)
		return
	}

	client := &runnerClient{
		hub:         globalRunnerHub,
		conn:        conn,
		send:        make(chan []byte, 256),
		classroomID: classroomID,
		hostname:    hostname,
	}

	client.hub.register <- client

	go client.writePump()
	go client.readPump()
}

// --- Classroom Policy Management (In-Memory for MVP) ---

type ClassroomPolicyConfig struct {
	AI        bool
	Games     bool
	Social    bool
	Streaming bool
	Anarchy   bool
	Manual    bool
}

// teacherSession tracks active teacher sessions with their WebSocket connection
type teacherSession struct {
	origin string
	conn   *websocket.Conn
}

var (
	classroomPolicies   = make(map[int]ClassroomPolicyConfig)
	classroomPoliciesMu sync.RWMutex

	// Teacher session tracking - maps classroom ID to teacher session info including WebSocket
	activeTeacherSessions   = make(map[int]teacherSession)
	activeTeacherSessionsMu sync.RWMutex
)

func UpdateClassroomPolicies(classroomID int, policies struct {
	AI        bool `json:"ai"`
	Games     bool `json:"games"`
	Social    bool `json:"social"`
	Streaming bool `json:"streaming"`
	Anarchy   bool `json:"anarchy"`
	Manual    bool `json:"manual"`
}) {
	classroomPoliciesMu.Lock()
	defer classroomPoliciesMu.Unlock()

	classroomPolicies[classroomID] = ClassroomPolicyConfig{
		AI:        policies.AI,
		Games:     policies.Games,
		Social:    policies.Social,
		Streaming: policies.Streaming,
		Anarchy:   policies.Anarchy,
		Manual:    policies.Manual,
	}
	log.Printf("Updated in-memory policies for classroom %d: %+v", classroomID, classroomPolicies[classroomID])
}

func GetClassroomPolicies(classroomID int) (ClassroomPolicyConfig, bool) {
	classroomPoliciesMu.RLock()
	defer classroomPoliciesMu.RUnlock()

	p, ok := classroomPolicies[classroomID]
	return p, ok
}

func ResetClassroomPolicies(classroomID int) {
	classroomPoliciesMu.Lock()
	defer classroomPoliciesMu.Unlock()

	delete(classroomPolicies, classroomID)
	log.Printf("Reset policies for classroom %d to default", classroomID)
}

// StartTeacherSession registers a new teacher session for a classroom
// Returns true if session was started, false if classroom is already being managed
// If false, returns the origin (IP) of the current session manager
// If the existing WebSocket connection is dead, it cleans up the session and allows the new one
func StartTeacherSession(classroomID int, origin string, conn *websocket.Conn) (bool, string) {
	activeTeacherSessionsMu.Lock()
	defer activeTeacherSessionsMu.Unlock()

	if session, exists := activeTeacherSessions[classroomID]; exists {
		// Check if the existing WebSocket connection is still alive
		if isWebSocketClosed(session.conn) {
			// Connection is dead, cleanup the old session
			log.Printf("Cleaned up dead teacher session for classroom %d (was from %s)", classroomID, session.origin)
			delete(activeTeacherSessions, classroomID)
		} else {
			// WebSocket is still alive, classroom is being actively managed
			return false, session.origin
		}
	}

	// Register this session with the WebSocket connection
	activeTeacherSessions[classroomID] = teacherSession{
		origin: origin,
		conn:   conn,
	}
	log.Printf("Started teacher session for classroom %d from origin %s", classroomID, origin)
	return true, ""
}

// EndTeacherSession unregisters a teacher session for a classroom
func EndTeacherSession(classroomID int) {
	activeTeacherSessionsMu.Lock()
	defer activeTeacherSessionsMu.Unlock()

	if session, exists := activeTeacherSessions[classroomID]; exists {
		delete(activeTeacherSessions, classroomID)
		log.Printf("Ended teacher session for classroom %d (was from origin %s)", classroomID, session.origin)
	}
}

// isWebSocketClosed checks if a WebSocket connection is closed/dead
// Returns true if the connection is closed or nil, false if still alive
func isWebSocketClosed(conn *websocket.Conn) bool {
	if conn == nil {
		return true
	}
	// Try to read the connection state - if it errors, it's closed
	// We use SetReadDeadline with immediate timeout to check without blocking
	conn.SetReadDeadline(time.Now())
	_, _, err := conn.ReadMessage()
	// Reset the deadline for actual use
	conn.SetReadDeadline(time.Time{})
	// If we got an error (including timeout), the connection is effectively dead
	return err != nil
}

// UpdateTeacherSessionConnection updates the WebSocket connection for an active teacher session
// This is called when the teacher establishes a WebSocket connection
func UpdateTeacherSessionConnection(classroomID int, origin string, conn *websocket.Conn) {
	activeTeacherSessionsMu.Lock()
	defer activeTeacherSessionsMu.Unlock()

	if session, exists := activeTeacherSessions[classroomID]; exists {
		// Update the connection for existing session
		session.conn = conn
		activeTeacherSessions[classroomID] = session
		log.Printf("Updated WebSocket connection for teacher session in classroom %d", classroomID)
	}
}

// ClearTeacherSessionConnection clears the WebSocket connection for a teacher session
// This is called when the WebSocket connection closes
func ClearTeacherSessionConnection(classroomID int) {
	activeTeacherSessionsMu.Lock()
	defer activeTeacherSessionsMu.Unlock()

	if session, exists := activeTeacherSessions[classroomID]; exists {
		session.conn = nil
		activeTeacherSessions[classroomID] = session
		log.Printf("Cleared WebSocket connection for teacher session in classroom %d", classroomID)
	}
}
