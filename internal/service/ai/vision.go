package ai

import (
	"context"
	"errors"
	"fmt"

	"github.com/openai/openai-go"
)

type visionInput struct {
	System, Prompt string
	Photos         []RatingPhoto
}

func visionUserMessage(prompt string, photos []RatingPhoto) openai.ChatCompletionMessageParamUnion {
	parts := []openai.ChatCompletionContentPartUnionParam{openai.TextContentPart(prompt)}
	for _, photo := range photos {
		parts = append(parts, openai.TextContentPart(photo.Label), openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{
			URL: fmt.Sprintf("data:%s;base64,%s", photo.ContentType, photo.Base64),
		}))
	}
	return openai.UserMessage(parts)
}

func (c *AIClient) completeVision(ctx context.Context, in visionInput) (string, error) {
	response, err := c.completeChat(ctx, openai.ChatCompletionNewParams{
		Model:          c.visionModel,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages:       []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(in.System), visionUserMessage(in.Prompt, in.Photos)},
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("failed to get a response from the vision provider")
	}
	if len(response.Choices) == 0 {
		return "", ErrUnparsableResponse
	}
	return response.Choices[0].Message.Content, nil
}
