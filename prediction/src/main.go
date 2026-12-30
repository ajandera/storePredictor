package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	model "github.com/ajandera/sp_model"
	"github.com/wagslane/go-rabbitmq"
)

const (
	consumerName = "predictor"
	queueName    = "prediction"
	// maxAttempts is how many times a failing job is tried before it is dropped.
	maxAttempts = 3
)

// process handles one delivery: it decodes the job, runs it and decides what to do
// with the message. Transient failures are re-published with an increased attempt
// counter (up to maxAttempts); invalid or permanently failing jobs are discarded
// (or dead-lettered when the queue has a dead-letter policy).
func process(body []byte, run func(Message) error, republish func([]byte) error, backoff func(attempt int)) rabbitmq.Action {
	var msg Message
	if err := json.Unmarshal(body, &msg); err != nil {
		log.Printf("discard invalid message %q: %v", string(body), err)
		return rabbitmq.NackDiscard
	}

	err := safeRun(run, msg)
	if err == nil {
		return rabbitmq.Ack
	}
	if IsPermanent(err) || msg.Attempt+1 >= maxAttempts {
		log.Printf("prediction for store %s failed permanently after %d attempt(s): %v", msg.StoreId, msg.Attempt+1, err)
		return rabbitmq.NackDiscard
	}

	log.Printf("prediction for store %s failed (attempt %d), retrying: %v", msg.StoreId, msg.Attempt+1, err)
	msg.Attempt++
	backoff(msg.Attempt)
	payload, errJSON := json.Marshal(msg)
	if errJSON != nil {
		return rabbitmq.NackDiscard
	}
	if errPub := republish(payload); errPub != nil {
		log.Printf("re-publish failed, requeue: %v", errPub)
		return rabbitmq.NackRequeue
	}
	return rabbitmq.Ack
}

// safeRun turns a panic in the job into an error, so one bad store cannot stop the worker.
func safeRun(run func(Message) error, msg Message) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return run(msg)
}

func postgresDsn(prefix string) string {
	return "host=" + os.Getenv(prefix+"_HOST") + " user=" + os.Getenv(prefix+"_USER") +
		" password=" + os.Getenv(prefix+"_PASSWORD") + " dbname=" + os.Getenv(prefix+"_DATABASE") +
		" port=" + os.Getenv(prefix+"_PORT") + " sslmode=disable"
}

// main function to run prediction model
func main() {
	repository := model.ClientsInit(postgresDsn("CLIENTS_DATA"), postgresDsn("CLIENTS_INFORMATION"))
	influx := model.ClientPredictedDataInit(os.Getenv("INFLUX_HOST"), os.Getenv("INFLUX_TOKEN"))
	org := os.Getenv("INFLUX_ORGANIZATION")
	log.Println("Connect to databases")

	conn, err := rabbitmq.NewConn(
		"amqp://"+os.Getenv("RABBIT_USER")+":"+os.Getenv("RABBIT_PASS")+"@"+os.Getenv("RABBIT_HOST"),
		rabbitmq.WithConnectionOptionsLogging,
	)
	if err != nil {
		log.Fatal("rabbitmq: ", err)
	}
	defer conn.Close()

	publisher, err := rabbitmq.NewPublisher(conn)
	if err != nil {
		log.Fatal("rabbitmq publisher: ", err)
	}
	defer publisher.Close()

	republish := func(payload []byte) error {
		return publisher.Publish(payload, []string{queueName},
			rabbitmq.WithPublishOptionsContentType("application/json"),
			rabbitmq.WithPublishOptionsPersistentDelivery)
	}
	backoff := func(attempt int) { time.Sleep(time.Duration(attempt) * 10 * time.Second) }

	consumer, err := rabbitmq.NewConsumer(
		conn,
		func(d rabbitmq.Delivery) rabbitmq.Action {
			log.Println("consumed: " + string(d.Body))
			return process(d.Body, func(msg Message) error {
				return calculate(repository, influx, org, msg)
			}, republish, backoff)
		},
		queueName,
		rabbitmq.WithConsumerOptionsConcurrency(1),
		rabbitmq.WithConsumerOptionsConsumerName(consumerName),
		// acknowledge only after the job finished
		rabbitmq.WithConsumerOptionsConsumerAutoAck(false),
	)
	if err != nil {
		log.Fatal("rabbitmq consumer: ", err)
	}
	defer consumer.Close()

	// block main thread - wait for shutdown signal
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	log.Println("awaiting jobs")
	log.Println("stopping consumer:", <-sigs)
}
