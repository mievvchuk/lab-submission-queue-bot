package api

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	heartbeat     = 25 * time.Second // Проксі закривають з'єднання, у якому довго немає даних.
	streamLimit   = 30 * time.Minute // Потім браузер під'єднується знову, і права перевіряються ще раз.
	streamsPerOne = 5
)

// Hub повідомляє відкритим екранам, яка черга змінилася. Самі дані екран читає через API зі своїми правами.
type Hub struct {
	mutex   sync.Mutex
	clients map[chan int32]int64
	closed  chan struct{}
}

func NewHub() *Hub { return &Hub{clients: map[chan int32]int64{}, closed: make(chan struct{})} }

// Close завершує потоки під час зупинки сервера: інакше він чекав би на відкриті екрани.
func (h *Hub) Close() { close(h.closed) }

// Publish викликають після збереження зміни. Повільний клієнт не затримує інших.
func (h *Hub) Publish(queueID int32) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	for client := range h.clients {
		select {
		case client <- queueID:
		default:
		}
	}
}

func (h *Hub) subscribe(telegramID int64) (chan int32, bool) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	count := 0
	for _, owner := range h.clients {
		if owner == telegramID {
			count++
		}
	}
	if count >= streamsPerOne {
		return nil, false
	}
	client := make(chan int32, 16)
	h.clients[client] = telegramID
	return client, true
}

func (h *Hub) unsubscribe(client chan int32) {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	delete(h.clients, client)
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	telegramID, err := s.identify(r)
	if err == nil {
		_, err = s.Students.Viewer(r.Context(), telegramID)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	client, ok := s.Events.subscribe(telegramID)
	if !ok {
		tooMany(w)
		return
	}
	defer s.Events.unsubscribe(client)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	stream := http.NewResponseController(w)
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	limit := time.NewTimer(streamLimit)
	defer limit.Stop()
	message := "retry: 3000\n\n"
	for {
		if _, err := fmt.Fprint(w, message); err != nil || stream.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.Events.closed:
			return
		case <-limit.C:
			return
		case id := <-client:
			message = fmt.Sprintf("event: queue\ndata: %d\n\n", id)
		case <-ticker.C:
			message = ": ping\n\n"
		}
	}
}
