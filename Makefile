.PHONY: up down logs clean api-test web-build intelligence-check
up:
	docker compose up --build

down:
	docker compose down

logs:
	docker compose logs -f

clean:
	docker compose down -v

api-test:
	cd apps/api && go test ./...

web-build:
	cd apps/web && npm run build

intelligence-check:
	python3 -m py_compile apps/intelligence/main.py
