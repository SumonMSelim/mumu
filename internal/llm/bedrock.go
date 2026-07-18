// Package llm calls Amazon Bedrock (Nova) via the Converse API with forced
// tool use, so every response is schema-validated JSON.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

type Client struct {
	br       *bedrockruntime.Client
	model    string
	fallback string
}

func New(cfg aws.Config, model, fallback string) *Client {
	return &Client{br: bedrockruntime.NewFromConfig(cfg), model: model, fallback: fallback}
}

// Tool describes the single output tool the model is forced to call.
type Tool struct {
	Name        string
	Description string
	// Schema is a JSON Schema object for the tool input.
	Schema map[string]any
}

// Generate asks the model to respond by calling the tool and returns the raw
// tool-input JSON. On any primary-model error it retries once on the fallback.
func (c *Client) Generate(ctx context.Context, system, user string, tool Tool) (json.RawMessage, error) {
	out, err := c.converse(ctx, c.model, system, user, tool)
	if err == nil {
		return out, nil
	}
	slog.Warn("primary model failed, retrying on fallback",
		"model", c.model, "fallback", c.fallback, "error", err)
	out, ferr := c.converse(ctx, c.fallback, system, user, tool)
	if ferr != nil {
		return nil, fmt.Errorf("bedrock: primary (%s): %w; fallback (%s): %v", c.model, err, c.fallback, ferr)
	}
	return out, nil
}

func (c *Client) converse(ctx context.Context, modelID, system, user string, tool Tool) (json.RawMessage, error) {
	res, err := c.br.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(modelID),
		System:  []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: system}},
		Messages: []types.Message{{
			Role:    types.ConversationRoleUser,
			Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: user}},
		}},
		ToolConfig: &types.ToolConfiguration{
			Tools: toolSpecs([]Tool{tool}),
			// "any" with a single tool forces that tool.
			ToolChoice: &types.ToolChoiceMemberAny{Value: types.AnyToolChoice{}},
		},
		InferenceConfig: &types.InferenceConfiguration{
			MaxTokens:   aws.Int32(2000),
			Temperature: aws.Float32(0.3),
		},
	})
	if err != nil {
		return nil, err
	}
	msg, ok := res.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return nil, fmt.Errorf("unexpected converse output type %T", res.Output)
	}
	for _, block := range msg.Value.Content {
		tu, ok := block.(*types.ContentBlockMemberToolUse)
		if !ok {
			continue
		}
		raw, err := documentJSON(tu.Value.Input)
		if err != nil {
			return nil, err
		}
		return raw, nil
	}
	return nil, fmt.Errorf("model %s returned no tool use (stop reason %s)", modelID, res.StopReason)
}

// ToolHandler executes one tool call from the model and returns text for the
// tool result. A returned error is fed back to the model as a failed call.
type ToolHandler func(ctx context.Context, name string, input json.RawMessage) (string, error)

// Chat runs a free-form tool-use loop: the model may call any of the tools
// (executed via handle) and finishes with a plain-text answer. On any
// primary-model error the individual turn is retried on the fallback model.
func (c *Client) Chat(ctx context.Context, system, user string, tools []Tool, handle ToolHandler, maxTurns int) (string, error) {
	msgs := []types.Message{{
		Role:    types.ConversationRoleUser,
		Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: user}},
	}}
	toolCfg := &types.ToolConfiguration{Tools: toolSpecs(tools)} // ToolChoice defaults to auto

	for turn := 0; turn < maxTurns; turn++ {
		res, err := c.converseTurn(ctx, c.model, system, msgs, toolCfg)
		if err != nil {
			slog.Warn("primary model failed, retrying turn on fallback",
				"model", c.model, "fallback", c.fallback, "error", err)
			res, err = c.converseTurn(ctx, c.fallback, system, msgs, toolCfg)
			if err != nil {
				return "", fmt.Errorf("bedrock chat turn %d: %w", turn, err)
			}
		}
		msg, ok := res.Output.(*types.ConverseOutputMemberMessage)
		if !ok {
			return "", fmt.Errorf("unexpected converse output type %T", res.Output)
		}
		msgs = append(msgs, msg.Value)

		if res.StopReason != types.StopReasonToolUse {
			var sb strings.Builder
			for _, block := range msg.Value.Content {
				if t, ok := block.(*types.ContentBlockMemberText); ok {
					sb.WriteString(t.Value)
				}
			}
			answer := strings.TrimSpace(sb.String())
			if answer == "" {
				return "", fmt.Errorf("model returned empty answer (stop reason %s)", res.StopReason)
			}
			return answer, nil
		}

		var results []types.ContentBlock
		for _, block := range msg.Value.Content {
			tu, ok := block.(*types.ContentBlockMemberToolUse)
			if !ok {
				continue
			}
			raw, err := documentJSON(tu.Value.Input)
			if err != nil {
				return "", err
			}
			name := aws.ToString(tu.Value.Name)
			out, herr := handle(ctx, name, raw)
			status := types.ToolResultStatusSuccess
			if herr != nil {
				slog.Warn("tool call failed", "tool", name, "error", herr)
				out, status = "tool error: "+herr.Error(), types.ToolResultStatusError
			}
			results = append(results, &types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
				ToolUseId: tu.Value.ToolUseId,
				Content:   []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: out}},
				Status:    status,
			}})
		}
		msgs = append(msgs, types.Message{Role: types.ConversationRoleUser, Content: results})
	}
	return "", fmt.Errorf("chat did not finish within %d turns", maxTurns)
}

func (c *Client) converseTurn(ctx context.Context, modelID, system string, msgs []types.Message, toolCfg *types.ToolConfiguration) (*bedrockruntime.ConverseOutput, error) {
	return c.br.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId:    aws.String(modelID),
		System:     []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: system}},
		Messages:   msgs,
		ToolConfig: toolCfg,
		InferenceConfig: &types.InferenceConfiguration{
			MaxTokens:   aws.Int32(1500),
			Temperature: aws.Float32(0.3),
		},
	})
}

func toolSpecs(tools []Tool) []types.Tool {
	out := make([]types.Tool, 0, len(tools))
	for _, t := range tools {
		out = append(out, &types.ToolMemberToolSpec{Value: types.ToolSpecification{
			Name:        aws.String(t.Name),
			Description: aws.String(t.Description),
			InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(t.Schema)},
		}})
	}
	return out
}

func documentJSON(doc document.Interface) (json.RawMessage, error) {
	var v any
	if err := doc.UnmarshalSmithyDocument(&v); err != nil {
		return nil, fmt.Errorf("decode tool input: %w", err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("re-encode tool input: %w", err)
	}
	return raw, nil
}
