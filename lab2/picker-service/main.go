package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
)

//go:embed index.html
var content embed.FS

type OrderEvent struct {
	OrderID string   `json:"order_id"`
	Items   []string `json:"items"`
	Time    string   `json:"time"`
}

type ProcessedMsg struct {
	OrderID   string
	Partition int32
	Offset    int64
}

var (
	mu      sync.Mutex
	history []ProcessedMsg
	maxLogs = 50
)

func main() {
	kafkaAddr := os.Getenv("KAFKA_ADDR")
	topic := os.Getenv("KAFKA_TOPIC")
	groupID := os.Getenv("KAFKA_GROUP")
	instanceName := os.Getenv("INSTANCE_NAME")

	if kafkaAddr == "" { kafkaAddr = "localhost:9092" }
	if topic == "" { topic = "orders" }
	if groupID == "" { groupID = "picker-group" }
	if instanceName == "" { instanceName = "picker-1" }

	// Создаем консьюмера
	c, err := kafka.NewConsumer(&kafka.ConfigMap{
		"bootstrap.servers": kafkaAddr,
		"group.id":          groupID,
		"auto.offset.reset": "earliest", // Читать с самого начала
		// Отключаем автоматический коммит оффсетов (для лабы лучше ручной, но пока оставим так)
		"enable.auto.commit": true,
	})
	if err != nil {
		log.Fatalf("Failed to create consumer: %s", err)
	}
	defer c.Close()

	// Подписываемся на топик
	err = c.SubscribeTopics([]string{topic}, nil)
	if err != nil {
		log.Fatalf("Failed to subscribe: %s", err)
	}

	go func() {
		log.Printf("Starting consumer for topic '%s' in group '%s'...", topic, groupID)
		for {
			// Читаем сообщение с таймаутом 100 мс
			msg, err := c.ReadMessage(100 * time.Millisecond)
			if err != nil {
				// Таймаут - это нормально, просто нет новых сообщений
				if err.(kafka.Error).Code() == kafka.ErrTimedOut {
					continue
				}
				log.Printf("Error reading: %v", err)
				continue
			}

			var ev OrderEvent
			json.Unmarshal(msg.Value, &ev)

			log.Printf("[%s] Processed order %s (Partition: %d, Offset: %d)", instanceName, ev.OrderID, msg.TopicPartition.Partition, msg.TopicPartition.Offset)

			// Имитация сборки
			time.Sleep(1 * time.Second)

			mu.Lock()
			history = append([]ProcessedMsg{{
				OrderID:   ev.OrderID,
				Partition: msg.TopicPartition.Partition,
				Offset:    int64(msg.TopicPartition.Offset),
			}}, history...)
			if len(history) > maxLogs {
				history = history[:maxLogs]
			}
			mu.Unlock()
		}
	}()

	tmpl := template.Must(template.ParseFS(content, "index.html"))

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		data := struct {
			InstanceName string
			Messages     []ProcessedMsg
		}{
			InstanceName: instanceName,
			Messages:     history,
		}
		mu.Unlock()
		tmpl.Execute(w, data)
	})

	fmt.Printf("Picker service (%s) listening on :8002\n", instanceName)
	http.ListenAndServe(":8002", nil)
}