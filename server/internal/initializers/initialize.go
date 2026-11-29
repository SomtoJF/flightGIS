package initializers

import (
	"fmt"
	"os"

	"github.com/somtoJF/flightGIS/internal/aipi"
	"github.com/somtoJF/flightGIS/internal/initializers/postgres"
	"gorm.io/gorm"
)

type Dependencies interface {
	GetDB() *gorm.DB
	GetAIPIClient() *aipi.AIPIClient
	Cleanup()
}

type dependencies struct {
	db         *gorm.DB
	aipiClient *aipi.AIPIClient
}

func (d *dependencies) GetDB() *gorm.DB {
	return d.db
}

func (d *dependencies) GetAIPIClient() *aipi.AIPIClient {
	return d.aipiClient
}

func (d *dependencies) Cleanup() {

}

func MakeDependencies() (Dependencies, error) {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("OPENROUTER_API_KEY environment variable is not set")
	}

	db, err := postgres.ConnectToPostgres()
	if err != nil {
		return nil, err
	}

	return &dependencies{
		db:         db,
		aipiClient: aipi.NewAIPIClient(apiKey),
	}, nil
}
