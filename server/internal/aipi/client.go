package aipi

import (
	"context"
	"fmt"

	localOpenRouter "github.com/somtoJF/flightGIS/internal/aipi/openrouter"
	"github.com/somtoJF/flightGIS/internal/aipi/types"
)

type AIPIClient struct {
	openRouterClient *localOpenRouter.OpenRouterProvider
}

func NewAIPIClient(apiKey string) *AIPIClient {
	return &AIPIClient{
		openRouterClient: localOpenRouter.NewOpenRouterProvider(apiKey),
	}
}

func (c *AIPIClient) GetCompletion(ctx context.Context, req types.AIPIRequest) (types.AIPIResponse, error) {
	return c.openRouterClient.GetCompletion(ctx, req)
}

func (c *AIPIClient) GetDecisionsCompletion(ctx context.Context, req types.JevRequest) (types.JevResponse, error) {
	response, err := c.openRouterClient.GetDecisionsCompletion(ctx, req)
	if err != nil {
		return types.JevResponse{}, fmt.Errorf("JEV completion: %w", err)
	}
	return response, nil
}
