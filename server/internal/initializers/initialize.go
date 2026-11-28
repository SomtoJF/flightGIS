package initializers

import (
	"github.com/somtoJF/flightGIS/internal/initializers/postgres"
	"gorm.io/gorm"
)

type Dependencies interface {
	GetDB() *gorm.DB
	Cleanup()
}

type dependencies struct {
	db *gorm.DB
}

func (d *dependencies) GetDB() *gorm.DB {
	return d.db
}

func (d *dependencies) Cleanup() {

}

func MakeDependencies() (Dependencies, error) {

	db, err := postgres.ConnectToPostgres()
	if err != nil {
		return nil, err
	}

	return &dependencies{
		db: db,
	}, nil
}
