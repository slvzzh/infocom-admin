package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	"github.com/segmentio/kafka-go"
)

//go:embed index.html
var content embed.FS

type OrderEvent struct {
	OrderID string   `json:"order_id"`
	Items   []string `json:"items"`
	Time    string   `json:"time"`
}

func main() {
	kafkaAddr := os.Getenv("KAFKA_ADDR")
	topic := os.Getenv("KAFKA_TOPIC")
	if kafkaAddr == "" { kafkaAddr = "localhost:9092" }
	if topic == "" { topic = "orders" }

	writer := &kafka.Writer{
		Addr:         kafka.TCP(kafkaAddr),
		Topic:        topic,
		Balancer:     &kafka.Hash{}, // Распределяет по партициям
		RequiredAcks: kafka.RequireAll,
		Async: false,
	}
	defer writer.Close()

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		data, _ := content.ReadFile("index.html")
		w.Header().Set("Content-Type", "text/html")
		w.Write(data)
	})

	http.HandleFunc("/create-order", func(w http.ResponseWriter, r *http.Request) {
		orderID := fmt.Sprintf("ord-%d", rand.Intn(10000))
		items := []string{"apple", "banana", "orange"}
		event := OrderEvent{OrderID: orderID, Items: items, Time: time.Now().Format(time.RFC3339)}
		payload, _ := json.Marshal(event)

		// Отправляем сообщение с ключом orderID, чтобы заказы с одинаковым ID шли в одну партицию
		msg := kafka.Message{
			Key:   []byte(orderID),
			Value: payload,
		}

		err := writer.WriteMessages(context.Background(), msg)
		if err != nil {
			log.Printf("ERROR sending message: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Возвращаем данные в UI, включая номер партиции и offset
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"order_id":  orderID,
			"items":     items,
			"partition": msg.Partition,
			"offset":    msg.Offset,
		})
	})

	log.Println("User service listening on :8001")
	http.ListenAndServe(":8001", nil)
}