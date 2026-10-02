# Health Admin Independent Study

Research prototype for automated understanding and organization of U.S. healthcare administrative documents.

## Weeks 3-4 scope

- Next.js web client
- Go API
- MySQL persistence
- MinIO/S3-compatible object storage
- Python document-intelligence service
- PDF upload and validation
- SHA-256 integrity fingerprinting
- Native PDF text extraction
- Document processing status
- Ground-truth, dataset, and experiment schema foundations

> Research prototype only. Do not upload real patient health information (PHI).

## Local startup

```bash
cp .env.example .env
docker compose up --build
```

Services:
- Web: http://localhost:3000
- API: http://localhost:8080
- Intelligence: http://localhost:7000
- MinIO Console: http://localhost:9001
- MySQL: localhost:3306
