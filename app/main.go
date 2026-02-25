package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

func main() {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()

	if prompt == "" {
		panic("Prompt must not be empty")
	}

	apiKey := os.Getenv("OPENROUTER_API_KEY")
	baseUrl := os.Getenv("OPENROUTER_BASE_URL")
	if baseUrl == "" {
		baseUrl = "https://openrouter.ai/api/v1"
	}

	if apiKey == "" {
		panic("Env variable OPENROUTER_API_KEY not found")
	}

	client := openai.NewClient(
		option.WithAPIKey(apiKey),
		option.WithBaseURL(baseUrl),
	)

	// ✅ Initial messages
	messages := []openai.ChatCompletionMessageParamUnion{
		{
			OfUser: &openai.ChatCompletionUserMessageParam{
				Content: openai.ChatCompletionUserMessageParamContentUnion{
					OfString: openai.String(prompt),
				},
			},
		},
	}

	// ✅ Tool definition
	tools := []openai.ChatCompletionToolUnionParam{
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Read",
			Description: openai.String("Read and return the contents of a file"),
			Parameters: openai.FunctionParameters{
				"type": "object",
				"properties": map[string]any{
					"file_path": map[string]any{
						"type":        "string",
						"description": "The path to the file to read",
					},
				},
				"required": []string{"file_path"},
			},
		}),
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Write",
			Description: openai.String("Write content to a file"),
			Parameters: openai.FunctionParameters{
				"type": "object",
				"properties": map[string]any{
					"file_path": map[string]any{
						"type": "string",
					},
					"content": map[string]any{
						"type": "string",
					},
				},
				"required": []string{"file_path", "content"},
			},
		}),
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Bash",
			Description: openai.String("Execute a shell command"),
			Parameters: openai.FunctionParameters{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{
						"type": "string",
					},
				},
				"required": []string{"command"},
			},
		}),
	}

	for {

		resp, err := client.Chat.Completions.New(context.Background(),
			openai.ChatCompletionNewParams{
				Model:    "anthropic/claude-haiku-4.5",
				Messages: messages,
				Tools:    tools,
			},
		)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if len(resp.Choices) == 0 {
			panic("No choices in response")
		}

		msg := resp.Choices[0].Message

		var toolCalls []openai.ChatCompletionMessageToolCallUnionParam

		for _, tc := range msg.ToolCalls {
			if tc.Type == "function" {
				toolCalls = append(toolCalls,
					openai.ChatCompletionMessageToolCallUnionParam{
						OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
							ID: tc.ID,
							Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
								Name:      tc.Function.Name,
								Arguments: tc.Function.Arguments,
							},
							Type: "function",
						},
					},
				)
			}
		}

		messages = append(messages, openai.ChatCompletionMessageParamUnion{
			OfAssistant: &openai.ChatCompletionAssistantMessageParam{
				Content: openai.ChatCompletionAssistantMessageParamContentUnion{
					OfString: openai.String(msg.Content),
				},
				ToolCalls: toolCalls,
			},
		})

		if len(msg.ToolCalls) == 0 {
			fmt.Print(msg.Content)
			return
		}

		for _, toolCall := range msg.ToolCalls {
			if toolCall.Type == "function" {

				switch toolCall.Function.Name {

				case "Read":

					var args struct {
						FilePath string `json:"file_path"`
					}

					err := json.Unmarshal(
						[]byte(toolCall.Function.Arguments),
						&args,
					)
					if err != nil {
						continue
					}

					content, err := os.ReadFile(args.FilePath)
					if err != nil {
						content = []byte(fmt.Sprintf("error: %v", err))
					}

					// Add tool result back to conversation
					messages = append(messages, openai.ChatCompletionMessageParamUnion{
						OfTool: &openai.ChatCompletionToolMessageParam{
							ToolCallID: toolCall.ID,
							Content: openai.ChatCompletionToolMessageParamContentUnion{
								OfString: openai.String(string(content)),
							},
						},
					})

				case "Write":
					var args struct {
						FilePath string `json:"file_path"`
						Content  string `json:"content"`
					}

					_ = json.Unmarshal([]byte(toolCall.Function.Arguments), &args)

					err := os.WriteFile(args.FilePath, []byte(args.Content), 0644)

					result := "success"
					if err != nil {
						result = fmt.Sprintf("error: %v", err)
					}
					// IMPORTANT: send result back to LLM
					messages = append(messages, openai.ChatCompletionMessageParamUnion{
						OfTool: &openai.ChatCompletionToolMessageParam{
							ToolCallID: toolCall.ID,
							Content: openai.ChatCompletionToolMessageParamContentUnion{
								OfString: openai.String(result),
							},
						},
					})

				case "Bash":
					var args struct {
						Command string `json:"command"`
					}

					_ = json.Unmarshal([]byte(toolCall.Function.Arguments), &args)

					// Execute command
					cmd := exec.Command("bash", "-c", args.Command)

					output, err := cmd.CombinedOutput()

					result := string(output)
					if err != nil {
						result = fmt.Sprintf("error: %v\n%s", err, output)
					}

					// Send result back to LLM
					messages = append(messages, openai.ChatCompletionMessageParamUnion{
						OfTool: &openai.ChatCompletionToolMessageParam{
							ToolCallID: toolCall.ID,
							Content: openai.ChatCompletionToolMessageParamContentUnion{
								OfString: openai.String(result),
							},
						},
					})

				}

			}
		}
	}
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	//fmt.Fprintln(os.Stderr, "Logs from your program will appear here!")

	// TODO: Uncomment the line below to pass the first stage
	//fmt.Print(resp.Choices[0].Message.Content)

}
