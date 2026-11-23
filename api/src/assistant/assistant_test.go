package assistant

import (
	"context"
	"encoding/json"
	"main/repo"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	model "github.com/ajandera/sp_model"
	"github.com/ajandera/sp_model/rdbsClientData"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRepo implements only what the tools use; any other call panics on the nil interface.
type fakeRepo struct {
	repo.Repository
	storeId   string
	permitted bool
}

func (f fakeRepo) IsPermitted(account, store string) bool { return f.permitted && store == f.storeId }
func (f fakeRepo) GetStoresByAccount(string) []rdbsClientInfo.Stores {
	return []rdbsClientInfo.Stores{{Id: uuid.MustParse(f.storeId), Url: "https://shop.cz", CountryCode: "CZ",
		ShoptetAccessToken: "TOP-SECRET", XmlFeed: "https://feed", Code: "SECRET-CODE"}}
}
func (f fakeRepo) GetSumVisitors(string) float64  { return 200 }
func (f fakeRepo) GetNumberOrders(string) float64 { return 10 }
func (f fakeRepo) GetSumOrder(string) float64     { return 1000 }
func (f fakeRepo) GetProducts(map[string]interface{}) []rdbsClientData.TopSellProduct {
	return []rdbsClientData.TopSellProduct{{ProductCode: "A1", Name: "Boty", Count: 3, Quantity: 5}}
}

// callTool runs a tool through a real MCP client/server pair.
func callTool(t *testing.T, f fakeRepo, name string, args any) *mcp.CallToolResult {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewServer(f, model.Influx{}, "acc").Connect(ctx, st, nil)
	require.NoError(t, err)
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	return res
}

func text(res *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func TestListStoresHidesSecrets(t *testing.T) {
	f := fakeRepo{storeId: uuid.NewString(), permitted: true}
	out := text(callTool(t, f, "list_stores", map[string]any{}))
	assert.Contains(t, out, f.storeId)
	assert.Contains(t, out, "shop.cz")
	for _, secret := range []string{"TOP-SECRET", "SECRET-CODE", "https://feed"} {
		assert.NotContains(t, out, secret)
	}
}

func TestStatsAndProducts(t *testing.T) {
	f := fakeRepo{storeId: uuid.NewString(), permitted: true}
	stats := text(callTool(t, f, "get_store_stats", map[string]any{"store_id": f.storeId}))
	assert.Contains(t, stats, `"conversion_rate_percent":5`)
	assert.Contains(t, stats, `"revenue_per_visitor":5`)
	assert.Contains(t, text(callTool(t, f, "top_products", map[string]any{"store_id": f.storeId})), "Boty")
}

func TestToolsRejectForeignOrInvalidStore(t *testing.T) {
	f := fakeRepo{storeId: uuid.NewString(), permitted: false}
	for _, tool := range []string{"get_store_stats", "top_products", "recent_orders", "predicted_orders", "predicted_visitors"} {
		for _, id := range []string{f.storeId, uuid.NewString(), "not-a-uuid", `x") |> drop()`} {
			res := callTool(t, f, tool, map[string]any{"store_id": id})
			assert.True(t, res.IsError, "%s %s", tool, id)
			assert.Contains(t, text(res), "not accessible")
		}
	}
}

// fakeOllama answers the first request with a tool call and the second with the final text.
func fakeOllama(t *testing.T, storeId string, requests *[]chatRequest) Config {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/chat", r.URL.Path)
		var req chatRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		*requests = append(*requests, req)
		last := req.Messages[len(req.Messages)-1]
		var reply map[string]any
		if last.Role == "tool" {
			reply = map[string]any{"message": map[string]any{"role": "assistant", "content": "Konverze je 5 %."}}
		} else {
			reply = map[string]any{"message": map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				map[string]any{"function": map[string]any{"name": "get_store_stats", "arguments": map[string]any{"store_id": storeId}}}}}}
		}
		json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(srv.Close)
	return Config{Host: srv.URL, Model: "qwen2.5:7b"}
}

func TestAskRunsToolLoop(t *testing.T) {
	f := fakeRepo{storeId: uuid.NewString(), permitted: true}
	var requests []chatRequest
	cfg := fakeOllama(t, f.storeId, &requests)

	answer, err := Ask(context.Background(), cfg, NewServer(f, model.Influx{}, "acc"), "Jaká je konverze?")
	require.NoError(t, err)
	assert.Equal(t, "Konverze je 5 %.", answer)

	require.Len(t, requests, 2)
	assert.Equal(t, "qwen2.5:7b", requests[0].Model)
	assert.False(t, requests[0].Stream)
	assert.Len(t, requests[0].Tools, 6)
	toolMsg := requests[1].Messages[len(requests[1].Messages)-1]
	assert.Equal(t, "tool", toolMsg.Role)
	assert.Contains(t, toolMsg.Content, "conversion_rate_percent")
}

func TestAskOllamaDown(t *testing.T) {
	_, err := Ask(context.Background(), Config{Host: "http://127.0.0.1:1", Model: "m"},
		NewServer(fakeRepo{storeId: uuid.NewString()}, model.Influx{}, "acc"), "hi")
	assert.ErrorContains(t, err, "ollama unreachable")
}

func TestAskGivesUpAfterTooManyToolRounds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"list_stores","arguments":{}}}]}}`))
	}))
	defer srv.Close()
	_, err := Ask(context.Background(), Config{Host: srv.URL, Model: "m"},
		NewServer(fakeRepo{storeId: uuid.NewString(), permitted: true}, model.Influx{}, "acc"), "loop")
	assert.ErrorContains(t, err, "tool rounds")
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "")
	t.Setenv("OLLAMA_MODEL", "")
	assert.Equal(t, Config{Host: "http://localhost:11434", Model: "qwen2.5:7b"}, ConfigFromEnv())
	t.Setenv("OLLAMA_HOST", "box:11434")
	t.Setenv("OLLAMA_MODEL", "qwen3:8b")
	assert.Equal(t, Config{Host: "http://box:11434", Model: "qwen3:8b"}, ConfigFromEnv())
}
