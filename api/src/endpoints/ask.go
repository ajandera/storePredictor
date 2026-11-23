package endpoints

import (
	"context"
	"encoding/json"
	"log"
	"main/assistant"
	"main/repo"
	"main/utils"
	"net/http"
	"time"

	model "github.com/ajandera/sp_model"
	"github.com/bitly/go-simplejson"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Question is the request body of the ask endpoint.
type Question struct {
	Text string `json:"text"`
}

const maxQuestionLength = 2000

// ProceedAsk answers a question with a local LLM (Ollama) that reads the
// stores of the logged account through MCP tools.

// POST
// @tags Ask
// @Summary Endpoint to ask the AI assistant about your stores
// @Description Endpoint to ask the AI assistant about your stores, answered by Ollama using MCP tools
// @Accept  json
// @Produce  json
// @Param   question body Question true "Question for the assistant"
// @Success 200 {object} utils.ResAsk
// @Failure 400 {object} utils.Res
// @Failure 401 {object} utils.Res
// @Failure 502 {object} utils.Res
// @Router /ask  [post]
func ProceedAsk(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}
	accountId, ok := authenticate(w, r)
	if !ok {
		return
	}

	var question Question
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&question); err != nil || question.Text == "" || len(question.Text) > maxQuestionLength {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid question")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	answer, err := assistant.Ask(ctx, assistant.ConfigFromEnv(), assistant.NewServer(m, i, accountId), question.Text)
	if err != nil {
		log.Println("ask:", err)
		utils.WriteJSONError(w, http.StatusBadGateway, "Assistant is not available")
		return
	}

	response := simplejson.New()
	response.Set("success", true)
	response.Set("answer", answer)
	payload, err := response.MarshalJSON()
	if err != nil {
		log.Print(err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(payload)
}

// MCP serves the store tools over streamable HTTP so external MCP clients
// (Claude Desktop, IDEs, ...) can use them. Requests need the same Bearer token as the REST API.

// POST
// @tags Ask
// @Summary MCP server (streamable HTTP, JSON-RPC)
// @Description Model Context Protocol endpoint exposing read-only store tools: list_stores, get_store_stats, top_products, recent_orders, predicted_orders, predicted_visitors
// @Accept  json
// @Produce  json
// @Success 200 {string} string "JSON-RPC response"
// @Failure 401 {object} utils.Res
// @Router /mcp  [post]
func MCP(m repo.Repository, i model.Influx) http.Handler {
	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		accountId, err := utils.ParseToken(utils.BearerToken(r), utils.TokenTypeAccess)
		if err != nil {
			return nil
		}
		return assistant.NewServer(m, i, accountId)
	}, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authenticate(w, r); !ok {
			return
		}
		handler.ServeHTTP(w, r)
	})
}
