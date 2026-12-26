# fiapx-video-service

Serviço de vídeos da FIAP X: recebe uploads, guarda os vídeos no storage S3, mantém o status de cada vídeo e entrega o `.zip` com os frames. Publica `video.uploaded` pelo **Transactional Outbox** e consome os eventos de status do processor.

Documentação completa da arquitetura: repositório `fiapx-docs`.

## Arquitetura

```text
cmd/video-service          composição (main)
internal/domain            Video e regras de transição de status
internal/application       casos de uso + portas (interfaces)
internal/infrastructure    postgres, cache (redis), storage (s3), messaging (rabbitmq)
internal/interfaces/httpapi  handlers HTTP, JWT, métricas
features/                  BDD (godog)
```

## API

| Método | Rota | Descrição |
| --- | --- | --- |
| `POST` | `/videos` | Upload multipart (campo `videos`, um ou mais arquivos). `202` com os vídeos `PENDING`. |
| `GET` | `/videos` | Lista os vídeos do usuário do token (cache Redis) |
| `GET` | `/videos/{id}/download` | Stream do zip (`404` para vídeo de outro usuário, `409` se ainda não está pronto) |
| `GET` | `/health`, `/metrics` | Health check e métricas Prometheus |

Todas as rotas de vídeo exigem `Authorization: Bearer <JWT HS256>` emitido pelo fiapx-web. Contrato OpenAPI: `fiapx-docs/api/video-service.openapi.yaml`.

## Eventos

| Direção | Routing key | Fila |
| --- | --- | --- |
| publica (via outbox) | `video.uploaded` | — |
| consome | `video.processing`, `video.processed`, `video.failed` | `video-service.status` (+ `.dlq`) |

## Configuração

| Variável | Padrão | Descrição |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Endereço HTTP |
| `DATABASE_URL` | — | Postgres `fiapx_frames` |
| `RABBITMQ_URL` | — | AMQP |
| `REDIS_ADDR` | `localhost:6379` | Cache |
| `JWT_SECRET` / `JWT_ISSUER` | — / `fiapx-web` | Validação do token |
| `STORAGE_ENDPOINT`, `STORAGE_ACCESS_KEY`, `STORAGE_SECRET_KEY`, `STORAGE_BUCKET` | — | Storage S3 |
| `MAX_UPLOAD_MB` | `1024` | Limite por requisição |
| `CACHE_TTL_SECONDS` | `30` | TTL da listagem |
| `OUTBOX_INTERVAL_MS` | `500` | Intervalo do relay |

## Rodando

O jeito recomendado é pelo `fiapx-infra` (`docker compose up -d --build`). Para desenvolver:

```bash
make build
make test       # unitários com -race
make bdd        # cenários BDD
make coverage   # gate de 80 %
make coverage-html   # relatório navegável em coverage.html
make lint
```

## Qualidade

- Cobertura: **96,9 %** (domain, application e interfaces)
- BDD: 4 cenários e 22 passos em `features/video_lifecycle.feature`
- CI: lint → testes → gate de cobertura → build e push da imagem no GHCR
