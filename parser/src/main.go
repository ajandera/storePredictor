package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	model "github.com/ajandera/sp_model"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/gocolly/colly/v2"
	"github.com/wagslane/go-rabbitmq"
)

const consumerName = "parser"

// Message is the parser job received from RabbitMQ.
type Message struct {
	StoreId string
}

// parsePercent converts texts like "98 %", "98,5%" or "0.98" to a ratio in [0, 1].
func parsePercent(text string) (float64, error) {
	clean := strings.NewReplacer("%", "", "\u00a0", "", " ", "", ",", ".").Replace(strings.TrimSpace(text))
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0, err
	}
	if v > 1 {
		v /= 100
	}
	if v < 0 || v > 1 {
		return 0, fmt.Errorf("percentage out of range: %q", text)
	}
	return v, nil
}

// openData computes store power and customer satisfaction from the parsed values
// (index 0: recommendation, index 1: stats badge).
func openData(values map[int]float64, perceivedValue float64) (storePower float64, satisfaction float64) {
	satisfaction = values[0]
	storePower = values[1]
	if storePower <= 0 {
		storePower = satisfaction * perceivedValue * 1.2
	}
	return storePower, satisfaction
}

// parser downloads verified reviews of the store from Heureka and stores open data.
func parser(store rdbsClientInfo.Stores, repository model.Repository) error {
	webalizeUrl := strings.Replace(store.Url, ".", "-", -1)
	baseUrl := "https://obchody.heureka.cz/" + webalizeUrl + "/recenze/overene"
	c := colly.NewCollector()
	values := map[int]float64{}
	found := false

	c.OnHTML(".c-shop-detail-recommendation__percentage, .c-stats-table__badge", func(e *colly.HTMLElement) {
		val, err := parsePercent(e.Text)
		if err != nil {
			log.Printf("store %s: cannot parse %q: %v", store.Id, e.Text, err)
			return
		}
		if _, ok := values[e.Index]; !ok {
			values[e.Index] = val
		}
		found = true
	})

	if err := c.Visit(baseUrl); err != nil {
		return fmt.Errorf("visit %s: %w", baseUrl, err)
	}
	c.Wait()
	if !found {
		log.Printf("store %s: no open data found on %s", store.Id, baseUrl)
		return nil
	}
	storePower, satisfaction := openData(values, store.PerceivedValue)
	repository.CreateOpenData(storePower, satisfaction, store.MaximalProductPrice,
		store.MinimalProductPrice, store.PerceivedValue, store.Id.String())
	return nil
}

func postgresDsn(prefix string) string {
	return "host=" + os.Getenv(prefix+"_HOST") + " user=" + os.Getenv(prefix+"_USER") +
		" password=" + os.Getenv(prefix+"_PASSWORD") + " dbname=" + os.Getenv(prefix+"_DATABASE") +
		" port=" + os.Getenv(prefix+"_PORT") + " sslmode=disable"
}

func main() {
	repository := model.ClientsInit(postgresDsn("CLIENTS_DATA"), postgresDsn("CLIENTS_INFORMATION"))

	conn, err := rabbitmq.NewConn(
		"amqp://"+os.Getenv("RABBIT_USER")+":"+os.Getenv("RABBIT_PASS")+"@"+os.Getenv("RABBIT_HOST"),
		rabbitmq.WithConnectionOptionsLogging,
	)
	if err != nil {
		log.Fatal("rabbitmq: ", err)
	}
	defer conn.Close()

	consumer, err := rabbitmq.NewConsumer(
		conn,
		func(d rabbitmq.Delivery) rabbitmq.Action {
			log.Printf("consumed: %v", string(d.Body))
			var message Message
			if err := json.Unmarshal(d.Body, &message); err != nil {
				log.Printf("discard invalid message: %v", err)
				return rabbitmq.NackDiscard
			}
			store := repository.GetStoreById(message.StoreId)
			if store.Url == "" {
				log.Printf("discard message: store %s not found", message.StoreId)
				return rabbitmq.NackDiscard
			}
			if err := parser(store, repository); err != nil {
				// the page is downloaded again on the next scheduled run
				log.Printf("parser for store %s failed: %v", message.StoreId, err)
				return rabbitmq.NackDiscard
			}
			return rabbitmq.Ack
		},
		"parser",
		rabbitmq.WithConsumerOptionsConcurrency(1),
		rabbitmq.WithConsumerOptionsConsumerName(consumerName),
	)
	if err != nil {
		log.Fatal("rabbitmq consumer: ", err)
	}
	defer consumer.Close()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	log.Println("awaiting jobs")
	log.Println("stopping consumer:", <-sigs)
}
