# Task Scheduler API

REST API w Go do zarządzania zaplanowanymi zadaniami (jobs), które mają cyklicznie wywoływać zewnętrzne adresy HTTP. Zadania i historia ich uruchomień są przechowywane w PostgreSQL, a harmonogram opisuje się wyrażeniami cron.

> **Status: projekt w trakcie rozwoju.** Działa zarządzanie zadaniami (CRUD), zapis historii uruchomień oraz wyliczanie następnego terminu z wyrażenia cron. Moduł, który faktycznie wykonuje żądania HTTP (worker), nie jest jeszcze zaimplementowany. Szczegóły w sekcji [Roadmapa](#roadmapa).

## Spis treści

- [Funkcje](#funkcje)
- [Stos technologiczny](#stos-technologiczny)
- [Struktura projektu](#struktura-projektu)
- [Wymagania](#wymagania)
- [Szybki start](#szybki-start)
- [Konfiguracja](#konfiguracja)
- [Migracje bazy danych](#migracje-bazy-danych)
- [Dokumentacja API](#dokumentacja-api)
- [Model danych](#model-danych)
- [Testy](#testy)
- [Komendy Make](#komendy-make)
- [Roadmapa](#roadmapa)

## Funkcje

- Tworzenie, podgląd, aktualizacja i usuwanie zadań (`jobs`).
- Harmonogram w standardowym formacie cron z 5 polami (minuta, godzina, dzień miesiąca, miesiąc, dzień tygodnia), obsługiwany przez `robfig/cron`.
- Wyszukiwanie zadań do uruchomienia (`next_run <= NOW()`).
- Zapis historii uruchomień (`job_runs`): status, czas startu i końca, błąd, czas trwania.
- Strukturalne logi JSON (`log/slog`) oraz logowanie żądań HTTP.
- Graceful shutdown (SIGINT/SIGTERM, do 30 s na zamknięcie serwera).
- Gotowe środowisko Docker Compose z bazą produkcyjną i testową.

## Stos technologiczny

| Obszar | Technologia |
| --- | --- |
| Język | Go 1.26 |
| Router HTTP | [chi](https://github.com/go-chi/chi) v5 |
| Logowanie | `log/slog` + [httplog](https://github.com/go-chi/httplog) v3 |
| Baza danych | PostgreSQL 17 (sterownik [pgx](https://github.com/jackc/pgx) v5 przez `database/sql`) |
| Harmonogram | [robfig/cron](https://github.com/robfig/cron) v3 |
| Konfiguracja | zmienne środowiskowe + [godotenv](https://github.com/joho/godotenv) |
| Migracje | [golang-migrate](https://github.com/golang-migrate/migrate) |
| Konteneryzacja | Docker, Docker Compose |

## Struktura projektu

```
.
├── main.go                  # punkt wejścia: logger, połączenie z bazą, routing, graceful shutdown
├── internal/
│   ├── handler/             # handlery HTTP
│   ├── repository/          # zapytania SQL (+ testy integracyjne)
│   ├── scheduler/           # obliczanie następnego uruchomienia z wyrażenia cron
│   ├── database/            # połączenia z bazą produkcyjną i testową
│   ├── model/               # struktury Job i JobRun
│   ├── worker/              # (jeszcze pusty) wykonywanie zadań
│   ├── service/             # (jeszcze pusty) logika biznesowa
│   ├── middleware/          # (jeszcze pusty) własne middleware
│   └── config/              # (jeszcze pusty) konfiguracja
├── migrations/              # migracje SQL (golang-migrate)
├── requestManualTests/      # przykładowe żądania .http do ręcznych testów
├── Dockerfile
├── docker-compose.yaml
└── Makefile
```

## Wymagania

- [Go](https://go.dev/dl/) 1.26 lub nowszy
- [Docker](https://www.docker.com/) i Docker Compose
- [golang-migrate CLI](https://github.com/golang-migrate/migrate/tree/master/cmd/migrate) (do migracji)
- GNU Make (opcjonalnie)

## Szybki start

### Wariant 1: API lokalnie, baza w Dockerze

1. Sklonuj repozytorium i utwórz plik `.env` (patrz [Konfiguracja](#konfiguracja)). Makefile wymaga jego istnienia.
2. Uruchom same bazy danych:

   ```bash
   docker compose up -d postgres postgres-test
   ```

3. Zastosuj migracje:

   ```bash
   make migrate-up
   ```

4. Uruchom aplikację:

   ```bash
   make run
   # lub: go run .
   ```

API będzie dostępne pod `http://localhost:8080`.

### Wariant 2: wszystko w Dockerze

```bash
docker compose up --build
```

Uruchomi to API (port `8080`), bazę `task_scheduler` (port `5432`) i bazę testową `task_scheduler_test` (port `5433`). Migracje trzeba zastosować osobno (`make migrate-up`), ponieważ nie są uruchamiane automatycznie.

> Uwaga: kontener `api` w `docker-compose.yaml` ma ustawiony `TEST_DATABASE_URL` na host `postgres-test`, który działa tylko wewnątrz sieci Dockera. Lokalnie, poza kontenerem, używaj `localhost:5433`.

## Konfiguracja

Aplikacja czyta zmienne środowiskowe, a lokalnie dodatkowo ładuje plik `.env` (jego brak generuje tylko ostrzeżenie).

| Zmienna | Wymagana | Opis | Domyślnie |
| --- | --- | --- | --- |
| `DATABASE_URL` | tak | Connection string do bazy produkcyjnej | brak (aplikacja nie wystartuje) |
| `TEST_DATABASE_URL` | do testów i migracji | Connection string do bazy testowej | brak |
| `PORT` | nie | Port serwera HTTP | `8080` |

Przykładowy `.env` dla pracy lokalnej:

```env
PORT=8080
DATABASE_URL=postgres://postgres:postgres@localhost:5432/task_scheduler?sslmode=disable
TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5433/task_scheduler_test?sslmode=disable
```

Plik `.env` jest w `.gitignore`, więc nie trafi do repozytorium.

## Migracje bazy danych

Migracje znajdują się w katalogu `migrations/`. Komendy Make stosują je na obu bazach (produkcyjnej i testowej):

```bash
make migrate-up      # zastosuj migracje
make migrate-down    # wycofaj migracje
make migrate-create  # utwórz nową parę plików migracji
```

Migracja `000001_create_jobs` tworzy tabele `jobs` oraz `job_runs`.

## Dokumentacja API

Adres bazowy: `http://localhost:8080`. Treść żądań to JSON (`Content-Type: application/json`).

| Metoda | Ścieżka | Opis |
| --- | --- | --- |
| `GET` | `/` | Strona główna (tekst) |
| `POST` | `/createjob` | Tworzy zadanie |
| `GET` | `/jobs/{id}` | Zwraca zadanie o podanym ID |
| `PATCH` | `/jobs/{id}` | Aktualizuje zadanie |
| `DELETE` | `/jobs/{id}` | Usuwa zadanie (`204 No Content`) |
| `POST` | `/createjobrun` | Zapisuje wpis o uruchomieniu zadania (`201 Created`) |
| `GET` | `/jobs` | Lista zadań *(endpoint tymczasowy)* |
| `GET` | `/jobruns` | Lista uruchomień *(endpoint tymczasowy)* |
| `GET` | `/duejobs` | Zadania, których termin już minął *(endpoint tymczasowy)* |

Endpointy oznaczone jako tymczasowe służą do podglądu podczas developmentu i zwracają dane jako zwykły tekst, nie JSON.

### Przykład: utworzenie zadania

```bash
curl -X POST http://localhost:8080/createjob \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Google health check",
    "url": "https://google.com",
    "method": "GET",
    "cron": "*/5 * * * *",
    "status": "ACTIVE",
    "retry_limit": 3,
    "timeout": 5,
    "next_run": "2027-01-03T18:00:00Z"
  }'
```

### Przykład: aktualizacja zadania

```bash
curl -X PATCH http://localhost:8080/jobs/<JOB_ID> \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Updated Google Health",
    "url": "https://google.com",
    "method": "GET",
    "cron": "*/5 * * * *",
    "status": "ACTIVE",
    "retry_limit": 5,
    "timeout": 10,
    "next_run": "2026-01-03T19:00:00Z"
  }'
```

`PATCH` podmienia wszystkie pola zadania, więc w żądaniu należy podać pełny zestaw danych.

### Przykład: zapis uruchomienia zadania

```bash
curl -X POST http://localhost:8080/createjobrun \
  -H "Content-Type: application/json" \
  -d '{
    "job_id": "<JOB_ID>",
    "status": "SUCCESS",
    "started_at": "2026-01-03T18:00:00Z",
    "finished_at": "2026-01-03T18:00:01Z",
    "error": "",
    "duration_ms": 60
  }'
```

Gotowe żądania do edytora (np. rozszerzenie REST Client w VS Code) znajdziesz w katalogu `requestManualTests/`.

## Model danych

### `jobs`

| Kolumna | Typ | Opis |
| --- | --- | --- |
| `id` | UUID | Klucz główny, generowany automatycznie |
| `name` | TEXT | Nazwa zadania |
| `url` | TEXT | Adres, który ma zostać wywołany |
| `method` | TEXT | Metoda HTTP (np. `GET`) |
| `cron` | TEXT | Wyrażenie cron (5 pól), opcjonalne |
| `status` | TEXT | Status zadania (np. `ACTIVE`) |
| `retry_limit` | INT | Maksymalna liczba ponowień |
| `timeout` | INT | Limit czasu żądania |
| `next_run` | TIMESTAMP | Termin następnego uruchomienia |
| `created_at` | TIMESTAMP | Data utworzenia |
| `updated_at` | TIMESTAMP | Data ostatniej zmiany |

### `job_runs`

| Kolumna | Typ | Opis |
| --- | --- | --- |
| `id` | UUID | Klucz główny, generowany automatycznie |
| `job_id` | UUID | Klucz obcy do `jobs(id)` |
| `status` | TEXT | Wynik uruchomienia |
| `started_at` | TIMESTAMP | Początek uruchomienia |
| `finished_at` | TIMESTAMP | Koniec uruchomienia |
| `error` | TEXT | Treść błędu, jeśli wystąpił |
| `duration_ms` | INT | Czas trwania w milisekundach |

## Testy

Testy repozytorium są testami integracyjnymi i wymagają działającej bazy testowej (`TEST_DATABASE_URL`) z zastosowanymi migracjami:

```bash
docker compose up -d postgres-test
make migrate-up
go test ./...
```

Testy pokrywają m.in. tworzenie, listowanie i usuwanie zadań oraz liczenie rekordów.

## Komendy Make

| Komenda | Działanie |
| --- | --- |
| `make run` | Uruchamia aplikację (`go run .`) |
| `make docker-build` | `docker compose up --build` |
| `make docker-up` | `docker compose up` |
| `make docker-down` | `docker compose down` |
| `make migrate-up` | Stosuje migracje na bazie produkcyjnej i testowej |
| `make migrate-down` | Wycofuje migracje na obu bazach |
| `make migrate-create` | Tworzy nową migrację w `migrations/` |

## Roadmapa

- [x] CRUD zadań
- [x] Zapis historii uruchomień
- [x] Obliczanie następnego terminu z wyrażenia cron
- [x] Migracje i środowisko Docker Compose
- [ ] Worker wykonujący zaległe zadania (żądania HTTP z timeoutem i ponowieniami)
- [ ] Automatyczna aktualizacja `next_run` po uruchomieniu
- [ ] Walidacja danych wejściowych (cron, metoda HTTP, status)
- [ ] Odpowiedzi w formacie JSON oraz właściwe kody błędów (np. `404` dla nieistniejącego zadania)
- [ ] Warstwa serwisowa, konfiguracja i własne middleware
- [ ] Uwierzytelnianie

## Licencja

Projekt udostępniony na licencji [MIT](LICENSE).
