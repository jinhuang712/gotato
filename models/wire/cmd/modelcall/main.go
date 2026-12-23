// Command modelcall calls a model once and prints its reply. It is the program
// that takes the model layer alone: it imports models and models/wire and
// nothing else of Gotato, so its size is what a program that only calls a
// model links, which scripts/models-measure.sh reads. It is a test tool and
// promises no contract.
//
//	modelcall -wire anthropic-messages -endpoint https://llm.example.com/v1/messages \
//		-model a-model -key-env LLM_API_KEY "Say hello."
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
)

// wires are the wire APIs the program speaks, by the name of each.
var wires = map[string]wire.API{
	"anthropic-messages":      wire.AnthropicMessages{},
	"openai-responses":        wire.Responses{},
	"openai-chat-completions": wire.ChatCompletions{},
	"google-gemini":           wire.Gemini{},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Getenv)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "modelcall:", err)
		os.Exit(1)
	}
}

// run calls the model that args name once with the prompt, and writes the
// reply's text to out. The key is read from the environment through env.
func run(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	model, prompt, err := parse(args, env)
	if err != nil {
		return err
	}
	reply, err := call(ctx, model, prompt)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, models.TextOf(reply))
	return err
}

// parse reads the model and the prompt from the arguments.
func parse(args []string, env func(string) string) (models.Model, string, error) {
	names := strings.Join(slices.Sorted(maps.Keys(wires)), ", ")
	flags := flag.NewFlagSet("modelcall", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	api := flags.String("wire", "anthropic-messages", "the wire API: "+names)
	endpoint := flags.String("endpoint", "", "the complete URL requests are posted to")
	name := flags.String("model", "", "the model's name")
	keyEnv := flags.String("key-env", "", "the environment variable that holds the API key; empty sends no key")
	if err := flags.Parse(args); err != nil {
		return nil, "", err
	}
	spoken, known := wires[*api]
	if !known {
		return nil, "", fmt.Errorf("the wire %q is none of %s", *api, names)
	}
	if flags.NArg() != 1 {
		return nil, "", errors.New("give the prompt as one argument")
	}
	key := ""
	if *keyEnv != "" {
		if key = env(*keyEnv); key == "" {
			return nil, "", fmt.Errorf("the environment variable %s is empty", *keyEnv)
		}
	}
	model, err := wire.New(spoken, wire.Connection{Endpoint: *endpoint, APIKey: key}, models.ModelConfig{
		Name:  *name,
		Facts: models.ModelFacts{Window: models.WindowUnknown()},
	})
	if err != nil {
		return nil, "", err
	}
	return model, flags.Arg(0), nil
}

// call sends one user text and reads the reply to its end. When the Model
// says it sends the request again, what was received is dropped, since the
// new reply is the whole reply.
func call(ctx context.Context, model models.Model, prompt string) (models.Message, error) {
	var reply *models.ReplyBuilder
	begin := func() { reply = models.NewReplyBuilder(models.Message{}, 0) }
	begin()
	ctx = models.WithModelRetryReporter(ctx, func(models.ModelRetry) { begin() })
	stream, err := model.Stream(ctx, models.ModelRequest{Messages: []models.Message{models.UserMessage(prompt)}})
	if err != nil {
		return models.Message{}, err
	}
	defer func() { _ = stream.Close() }()
	for !reply.Done() {
		event, err := stream.Recv(ctx)
		if err != nil {
			return models.Message{}, err
		}
		if err := reply.Add(event); err != nil {
			return models.Message{}, err
		}
	}
	return reply.Message(), nil
}
