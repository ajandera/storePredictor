package assistant

import (
	"context"
	"os"
	"testing"

	model "github.com/ajandera/sp_model"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestLiveOllama talks to a real Ollama: OLLAMA_LIVE=1 go test ./assistant -run Live -v
func TestLiveOllama(t *testing.T) {
	if os.Getenv("OLLAMA_LIVE") == "" {
		t.Skip("set OLLAMA_LIVE=1 to run against a local Ollama")
	}
	f := fakeRepo{storeId: uuid.NewString(), permitted: true}
	answer, err := Ask(context.Background(), ConfigFromEnv(), NewServer(f, model.Influx{}, "acc"),
		"Jaká je konverze mého obchodu a kolik mám návštěvníků?")
	require.NoError(t, err)
	t.Log(answer)
	require.Contains(t, answer, "5")
}
