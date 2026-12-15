package gothreadstest

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func NewItemService(pool *pgxpool.Pool) *service.ItemService {
	return service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool)})
}
