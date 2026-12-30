package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	model "github.com/ajandera/sp_model"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/bitly/go-simplejson"
	"github.com/wagslane/go-rabbitmq"
)

// Source is the part of the repository used by the producer.
type Source interface {
	GetAccounts() []rdbsClientInfo.Accounts
	GetStoresByAccount(accountId string) []rdbsClientInfo.Stores
}

// produce queues an open data parser job for every store. A failed publish is logged
// and the remaining stores are still queued. It returns the number of queued and failed jobs.
func produce(m Source, publish func([]byte) error) (queued int, failed int) {
	log.Println("Start parser producer")
	for _, account := range m.GetAccounts() {
		for _, store := range m.GetStoresByAccount(account.Id.String()) {
			message := simplejson.New()
			message.Set("storeId", store.Id)
			res, err := message.MarshalJSON()
			if err == nil {
				err = publish(res)
			}
			if err != nil {
				log.Printf("queue parser for store %s failed: %v", store.Id, err)
				failed++
				continue
			}
			queued++
		}
	}
	log.Printf("Parser producer finished: %d jobs queued, %d failed", queued, failed)
	return queued, failed
}

// parseScheduleAt parses "HH:MM".
func parseScheduleAt(value string) (int, int, error) {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("want HH:MM, got %q", value)
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("want HH:MM, got %q", value)
	}
	return h, m, nil
}

// nextRun returns the next time at hour:minute after now.
func nextRun(now time.Time, hour, minute int) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func postgresDsn(prefix string) string {
	return "host=" + os.Getenv(prefix+"_HOST") + " user=" + os.Getenv(prefix+"_USER") +
		" password=" + os.Getenv(prefix+"_PASSWORD") + " dbname=" + os.Getenv(prefix+"_DATABASE") +
		" port=" + os.Getenv(prefix+"_PORT") + " sslmode=disable"
}

// main queues parser jobs once at start and then every day at SCHEDULE_AT
// (HH:MM, default 01:00). RUN_ONCE=true runs once and exits (for an external cron).
func main() {
	repository := model.ClientsInit(postgresDsn("CLIENTS_DATA"), postgresDsn("CLIENTS_INFORMATION"))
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

	publish := func(payload []byte) error {
		return publisher.Publish(payload, []string{"parser"},
			rabbitmq.WithPublishOptionsContentType("application/json"),
			rabbitmq.WithPublishOptionsPersistentDelivery)
	}

	if os.Getenv("RUN_ONCE") == "true" {
		if _, failed := produce(repository, publish); failed > 0 {
			os.Exit(1)
		}
		return
	}

	scheduleAt := os.Getenv("SCHEDULE_AT")
	if scheduleAt == "" {
		scheduleAt = "01:00"
	}
	hour, minute, err := parseScheduleAt(scheduleAt)
	if err != nil {
		log.Fatal("SCHEDULE_AT: ", err)
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	produce(repository, publish)
	for {
		next := nextRun(time.Now(), hour, minute)
		log.Println("Next run at", next.Format(time.RFC3339))
		select {
		case <-time.After(time.Until(next)):
			produce(repository, publish)
		case sig := <-sigs:
			log.Println("stopping producer:", sig)
			return
		}
	}
}
