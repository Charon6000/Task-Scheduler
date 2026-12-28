# Task Scheduler API

[![CI](https://github.com/Charon6000/Task-Scheduler/actions/workflows/ci.yml/badge.svg)](https://github.com/Charon6000/Task-Scheduler/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

REST API w Go do zarządzania zaplanowanymi zadaniami (jobs), które cyklicznie wywołują zewnętrzne adresy HTTP. Harmonogram opisuje się wyrażeniem cron, a zadania wykonuje pula workerów działająca współbieżnie, z ponawianiem nieudanych prób (retry z exponential backoff). Zadania i pełna historia ich uruchomień są przechowywane w PostgreSQL.

> **Status: projekt w trakcie rozwoju.** Działa cały rdzeń: zarządzanie zadaniami (CRUD), scheduler, pula workerów, wykonywanie żądań HTTP, retry z backoffem, historia uruchomień i graceful shutdown. Pozostałe prace (walidacja, REST-owe ścieżki, warstwa serwisowa, metryki) są w [Roadmapie](#roadmapa).

## Spis treści

- [Funkcje](#funkcje)
- [Architektura](#architektura)
- [Jak działa wykonywanie zadań](#jak-działa-wykonywanie-zadań)
- [Stos technologiczny](#stos-technologiczny)
- [Struktura projektu](#struktura-projektu)
- [Szybki start](#szybki-start)
- [Konfiguracja](#konfiguracja)
- [Migracje bazy danych](#migracje-bazy-danych)
- [Dokumentacja API](#dokumentacja-api)
- [Model danych](#model-danych)
- [Testy](#testy)
- [Continuous integration](#continuous-integration)
- [Komendy Make](#komendy-make)
- [Roadmapa](#roadmapa)

## Funkcje

- Tworzenie, podgląd, aktualizacja i usuwanie zadań (`jobs`).
- Harmonogram w standardowym formacie cron z 5 polami (minuta, godzina, dzień miesiąca, miesiąc, dzień tygodnia), obsługiwany przez `robfig/cron`. Zadanie bez wyrażenia cron wykonuje się jednorazowo.
- **Scheduler** w osobnej goroutine, który co `POLL_INTERVAL` wyszukuje zadania gotowe do uruchomienia i przekazuje je do kolejki.
- **Pula workerów** (`WORKER_COUNT` goroutines) wykonująca zadania równolegle.
- **Wykonawca HTTP** (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`) z osobnym timeoutem dla każdego zadania.
- **Retry z exponential backoff** (1 s, 2 s, 4 s, 8 s, 16 s, następnie 30 s) tylko dla błędów przejściowych.
- Zapis historii uruchomień (`job_runs`): status, czas startu i końca, błąd, czas trwania.
- Bezpieczne pobieranie zadań: `FOR UPDATE SKIP LOCKED` oraz dzierżawa (lease), dzięki czemu zadanie nie wykona się dwa razy i nie ginie po awarii aplikacji.
- **Graceful shutdown**: po SIGINT/SIGTERM scheduler przestaje pobierać zadania, workery kończą rozpoczęte, a dopiero potem zamykany jest serwer i baza (limit 30 s).
- Strukturalne logi JSON (`log/slog`) oraz logowanie żądań HTTP.
- Gotowe środowisko Docker Compose z bazą produkcyjną i testową oraz CI na GitHub Actions z testami integracyjnymi na prawdziwym PostgreSQL.

## Architektura

Obsługa żądań API:

```mermaid
flowchart LR
    Client["Klient HTTP"] --> Handler["Handler<br/>internal/handler"]
    Handler --> Repository["Repository<br/>internal/repository"]
    Repository --> Postgres[("PostgreSQL")]
```

Wykonywanie zadań (działa niezależnie od API):

```mermaid
flowchart TD
    DB[("PostgreSQL<br/>tabela jobs")] -->|"ClaimDueJobs<br/>FOR UPDATE SKIP LOCKED"| Scheduler["Scheduler<br/>jedna goroutine"]
    Scheduler -->|"jobsChan<br/>(kanał z buforem)"| Pool["Worker Pool<br/>N goroutines"]
    Pool --> Executor["HTTP Executor<br/>timeout + retry/backoff"]
    Executor -->|"żądanie HTTP"| Target["Zewnętrzny URL"]
    Pool -->|"SaveRun, Reschedule / Complete"| DB
```

Pakiety `scheduler` i `worker` nie zależą od bazy danych ani od siebie nawzajem. Komunikują się przez małe interfejsy (`Claimer`, `Store`, `Executor`), a implementację bazodanową dostarcza `repository.Store`. Dzięki temu ich logikę (retry, współbieżność, zamykanie) da się testować bez sieci i bazy.

## Jak działa wykonywanie zadań

1. **Pobranie.** Scheduler wywołuje `ClaimDueJobs`, czyli jedno zapytanie SQL, które wybiera zadania ze statusem `ACTIVE` i `next_run <= teraz`, blokuje je (`FOR UPDATE SKIP LOCKED`) i od razu przesuwa `next_run` na koniec dzierżawy. Kilka instancji aplikacji nigdy nie dostanie tego samego zadania. Scheduler pobiera tylko tyle zadań, ile mieści się w kolejce, więc wolne workery nie powodują zalegania pobranych zadań.
2. **Wykonanie.** Wolny worker odbiera zadanie z kanału i wysyła żądanie HTTP. Zadanie jest udane, jeśli odpowiedź ma status 2xx/3xx.
3. **Retry.** Przy błędach przejściowych worker ponawia próbę (do `retry_limit` razy) z rosnącym opóźnieniem:

   | Wynik próby | Ponawiane? |
   | --- | --- |
   | 5xx, 429, 408 | tak |
   | timeout, `connection refused`, inny błąd sieciowy | tak |
   | pozostałe 4xx (np. 404) | nie, to błąd konfiguracji zadania |
   | nieobsługiwana metoda, błędny URL | nie |
   | przerwanie przez zamykanie aplikacji | nie |

4. **Zapis wyniku.** Po wszystkich próbach powstaje jeden wpis w `job_runs` (`SUCCESS` lub `FAILED`, z komunikatem błędu i liczbą prób).
5. **Następny termin.** Dla zadania z cronem worker liczy kolejny `next_run` **od chwili obecnej**, więc zaległe zadanie nie odpala się wielokrotnie „na nadrobienie". Zadanie jednorazowe dostaje status `COMPLETED` (lub `FAILED`). Zadanie z błędnym wyrażeniem cron dostaje status `FAILED`, żeby nie było pobierane w kółko.

**Dlaczego dzierżawa (lease).** Przy pobraniu `next_run` trafia w przyszłość o czas wystarczający na wszystkie próby: `(timeout + 30 s) × (retry_limit + 1) + 60 s`. Po zakończeniu worker ustawia właściwy termin. Jeśli aplikacja padnie w trakcie, dzierżawa wygaśnie i zadanie wykona się ponownie, więc zadania nie giną (semantyka *at-least-once*).

**Graceful shutdown.** Po SIGINT/SIGTERM: (1) scheduler przestaje pobierać zadania i zamyka kanał, (2) workery kończą zadania w toku i w kolejce, (3) zamykany jest serwer HTTP, (4) zamykana jest baza. Jeśli workery nie zdążą w 30 s, zadania w toku są przerywane i wrócą po wygaśnięciu dzierżawy.

**Strefy czasowe.** `next_run`, `started_at` i `finished_at` są zapisywane jako czas UTC. Wyrażenia cron są interpretowane w strefie czasowej procesu (w kontenerze Docker domyślnie UTC).

## Stos technologiczny

| Obszar | Technologia |
| --- | --- |
| Język | Go 1.26 |
| Router HTTP | [chi](https://github.com/go-chi/chi) v5 |
| Logowanie | `log/slog` + [httplog](https://github.com/go-chi/httplog) v3 |
| Baza danych | PostgreSQL 17 (sterownik [pgx](https://github.com/jackc/pgx) v5 przez `database/sql`) |
| Harmonogram | [robfig/cron](https://github.com/robfig/cron) v3 |
| Współbieżność | goroutines, channels, `sync.WaitGroup`, `context` |
| Konfiguracja | zmienne środowiskowe + [godotenv](https://github.com/joho/godotenv) |
| Migracje | [golang-migrate](https://github.com/golang-migrate/migrate) |
| Konteneryzacja | Docker, Docker Compose |
| CI | GitHub Actions |

## Struktura projektu

```
.
├── main.go                  # punkt wejścia: konfiguracja, routing, scheduler, workery, graceful shutdown
├── internal/
│   ├── config/              # odczyt i walidacja zmiennych środowiskowych
│   ├── handler/             # handlery HTTP
│   ├── repository/          # zapytania SQL: repository.go (CRUD) i store.go (scheduler + workery)
│   ├── scheduler/           # pętla pobierająca zadania (Run) i liczenie terminów z cron (CalcNextRun)
│   ├── worker/              # pula workerów, wykonawca HTTP, retry i backoff
│   ├── database/            # połączenia z bazą produkcyjną i testową
│   ├── model/               # struktury Job i JobRun
│   ├── service/             # (jeszcze pusty) logika biznesowa
│   └── middleware/          # (jeszcze pusty) własne middleware
├── migrations/              # migracje SQL (golang-migrate)
├── requestManualTests/      # przykładowe żądania .http do ręcznych testów
├── .github/workflows/       # CI
├── .env.example             # wzór pliku konfiguracyjnego
├── Dockerfile
├── docker-compose.yaml
└── Makefile
```

## Szybki start

Wymagania: [Go](https://go.dev/dl/) 1.26+, [Docker](https://www.docker.com/) z Docker Compose, [golang-migrate CLI](https://github.com/golang-migrate/migrate/tree/master/cmd/migrate) oraz GNU Make (opcjonalnie).

### Wariant 1: API lokalnie, baza w Dockerze

```bash
cp .env.example .env                              # Makefile i testy czytają ten plik
docker compose up -d postgres postgres-test       # same bazy danych
make migrate-up                                   # migracje na obu bazach
make run                                          # lub: go run .
```

API będzie dostępne pod `http://localhost:8080`.

### Wariant 2: wszystko w Dockerze

```bash
docker compose up --build
```

Uruchomi to API (port `8080`), bazę `task_scheduler` (port `5432`) i bazę testową `task_scheduler_test` (port `5433`). Migracje trzeba zastosować osobno (`make migrate-up`), ponieważ nie są uruchamiane automatycznie.

> Kontener `api` ma `TEST_DATABASE_URL` ustawiony na host `postgres-test`, który istnieje tylko w sieci Dockera. Poza kontenerem używaj `localhost:5433`.

### Zobacz to w działaniu

Zadanie z terminem w przeszłości zostanie wykonane przez scheduler od razu, a potem co minutę:

```bash
curl -X POST http://localhost:8080/createjob \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Example health check",
    "url": "https://example.com",
    "method": "GET",
    "cron": "*/1 * * * *",
    "status": "ACTIVE",
    "retry_limit": 3,
    "timeout": 5,
    "next_run": "2026-01-01T00:00:00Z"
  }'

curl http://localhost:8080/jobruns     # historia uruchomień
```

W logach aplikacji (JSON) zobaczysz kolejne zdarzenia: `queued due jobs`, `job finished` oraz `attempt failed, will retry` przy błędach.

## Konfiguracja

Aplikacja czyta zmienne środowiskowe, a lokalnie dodatkowo ładuje plik `.env` (jego brak generuje tylko ostrzeżenie). Gotowy wzór to [`.env.example`](.env.example). Niepoprawna wartość powoduje zatrzymanie aplikacji z czytelnym komunikatem.

| Zmienna | Wymagana | Opis | Domyślnie |
| --- | --- | --- | --- |
| `DATABASE_URL` | tak | Connection string do bazy produkcyjnej | brak (aplikacja nie wystartuje) |
| `TEST_DATABASE_URL` | do testów i migracji | Connection string do bazy testowej | brak |
| `PORT` | nie | Port serwera HTTP | `8080` |
| `WORKER_COUNT` | nie | Liczba workerów (zadań wykonywanych równolegle) | `5` |
| `QUEUE_SIZE` | nie | Pojemność kolejki między schedulerem a workerami | `100` |
| `POLL_INTERVAL` | nie | Jak często scheduler szuka zadań (np. `500ms`, `2s`) | `1s` |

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
| `POST` | `/createjobrun` | Ręcznie zapisuje wpis o uruchomieniu (`201 Created`) |
| `GET` | `/jobs` | Lista zadań *(endpoint tymczasowy)* |
| `GET` | `/jobruns` | Lista uruchomień *(endpoint tymczasowy)* |
| `GET` | `/duejobs` | Zadania, których termin już minął *(endpoint tymczasowy)* |

Endpointy oznaczone jako tymczasowe służą do podglądu podczas developmentu i zwracają dane jako zwykły tekst, nie JSON. Docelowy kształt API (REST-owe ścieżki, JSON, walidacja) jest w [Roadmapie](#roadmapa).

### Pola zadania

| Pole | Opis |
| --- | --- |
| `name`, `url`, `method` | Nazwa oraz adres i metoda wywoływanego żądania (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`). Dozwolone są tylko adresy `http` i `https`. |
| `cron` | Wyrażenie cron z 5 polami. Puste oznacza zadanie jednorazowe. |
| `status` | `ACTIVE` oznacza, że zadanie jest wykonywane. Inne wartości (np. `PAUSED`) są pomijane przez scheduler. Statusy nadawane przez aplikację: `COMPLETED`, `FAILED`. |
| `retry_limit` | Liczba **ponowień** po pierwszej próbie (`3` oznacza do 4 prób). |
| `timeout` | Limit czasu jednej próby w **sekundach** (dla wartości `<= 0` używane jest 10 s). |
| `next_run` | Termin pierwszego uruchomienia (UTC). Data z przeszłości oznacza „uruchom od razu". |

### Przykład: aktualizacja zadania

```bash
curl -X PATCH http://localhost:8080/jobs/<JOB_ID> \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Updated health check",
    "url": "https://example.com",
    "method": "GET",
    "cron": "*/5 * * * *",
    "status": "ACTIVE",
    "retry_limit": 5,
    "timeout": 10,
    "next_run": "2027-01-03T19:00:00Z"
  }'
```

`PATCH` podmienia wszystkie pola zadania, więc w żądaniu należy podać pełny zestaw danych.

Gotowe żądania do edytora (np. rozszerzenie REST Client w VS Code), także do ręcznego zapisu uruchomienia (`/createjobrun`), są w katalogu `requestManualTests/`.

## Model danych

### `jobs`

| Kolumna | Typ | Opis |
| --- | --- | --- |
| `id` | UUID | Klucz główny, generowany automatycznie |
| `name` | TEXT | Nazwa zadania |
| `url` | TEXT | Adres, który ma zostać wywołany |
| `method` | TEXT | Metoda HTTP (np. `GET`) |
| `cron` | TEXT | Wyrażenie cron (5 pól), opcjonalne |
| `status` | TEXT | Status zadania (`ACTIVE`, `COMPLETED`, `FAILED`, ...) |
| `retry_limit` | INT | Maksymalna liczba ponowień |
| `timeout` | INT | Limit czasu jednej próby (sekundy) |
| `next_run` | TIMESTAMP | Termin następnego uruchomienia (UTC); w trakcie wykonywania koniec dzierżawy |
| `created_at` | TIMESTAMP | Data utworzenia |
| `updated_at` | TIMESTAMP | Data ostatniej zmiany |

### `job_runs`

| Kolumna | Typ | Opis |
| --- | --- | --- |
| `id` | UUID | Klucz główny, generowany automatycznie |
| `job_id` | UUID | Klucz obcy do `jobs(id)` |
| `status` | TEXT | `SUCCESS` lub `FAILED` |
| `started_at` | TIMESTAMP | Początek pierwszej próby (UTC) |
| `finished_at` | TIMESTAMP | Koniec ostatniej próby (UTC) |
| `error` | TEXT | Treść błędu i liczba prób, jeśli wystąpił |
| `duration_ms` | INT | Łączny czas wszystkich prób w milisekundach |

## Testy

```bash
make test         # go test -race -count=1 ./...
```

Testy dzielą się na dwie grupy:

- **Jednostkowe** (bez bazy i sieci): konfiguracja, scheduler, pula workerów, retry i backoff, wykonawca HTTP (na lokalnym `httptest.Server`) oraz odrzucanie niepoprawnego JSON-a w handlerach. Uruchamiają się zawsze.
- **Integracyjne** (pakiet `repository`): CRUD, zapis historii, atomowe pobieranie zadań, w tym test kilku równoległych klientów, oraz testy end-to-end całego potoku scheduler → worker → HTTP → baza z lokalnym serwerem w roli zewnętrznego adresu. Wymagają bazy testowej:

  ```bash
  docker compose up -d postgres-test
  make migrate-up
  make test
  ```

  Gdy `TEST_DATABASE_URL` nie jest ustawione, testy integracyjne są pomijane (`SKIP`). W CI (zmienna `CI`) brak bazy jest błędem, więc nie da się przypadkiem przejść na zielono bez testów.

Wszystkie testy uruchamiane są z detektorem wyścigów (`-race`). Testy integracyjne korzystają ze wspólnej bazy, dlatego tylko pakiet `repository` łączy się z bazą.

## Continuous integration

Workflow GitHub Actions ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) działa przy każdym pushu i pull requeście do `main`:

1. Sprawdzenie formatowania (`gofmt`)
2. `go vet`
3. Zastosowanie migracji na usłudze PostgreSQL 17 uruchomionej w workflow
4. Testy z detektorem wyścigów i pokryciem (wynik dla każdego pakietu jest w logu)
5. Kompilacja (`go build ./...`)

Wersja Go jest brana z `go.mod`, więc plik modułu pozostaje jedynym źródłem prawdy.

## Komendy Make

`make run`, `make test`, `make docker-up`, `make docker-down`, `make docker-build`, `make migrate-up`, `make migrate-down`, `make migrate-create`. Szczegóły w [Makefile](Makefile).

## Roadmapa

Zrobione:

- [x] CRUD zadań
- [x] Migracje i środowisko Docker Compose
- [x] Scheduler pobierający zadania do uruchomienia (`FOR UPDATE SKIP LOCKED` + dzierżawa)
- [x] Pula workerów (goroutines, channels, `WaitGroup`, `context`)
- [x] Wykonawca HTTP z timeoutem
- [x] Retry z exponential backoff
- [x] Zapis historii uruchomień i automatyczna aktualizacja `next_run`
- [x] Graceful shutdown scheduler → workery → serwer → baza
- [x] Konfiguracja przez zmienne środowiskowe
- [x] Testy jednostkowe i integracyjne oraz CI z prawdziwym PostgreSQL

Planowane:

- [ ] REST-owe ścieżki (`POST /jobs` zamiast `/createjob`) i `GET /jobs/{id}/runs`
- [ ] Odpowiedzi w formacie JSON i właściwe kody błędów (np. `404` dla nieistniejącego zadania)
- [ ] Walidacja danych wejściowych (URL, cron, metoda HTTP, status, zakres `retry_limit` i `timeout`)
- [ ] Warstwa serwisowa i własne middleware (recovery, request ID)
- [ ] Nagłówki i treść żądania w zadaniach (`headers`, `body`)
- [ ] Endpoint `/health`
- [ ] Metryki Prometheus i dokumentacja Swagger
- [ ] Uwierzytelnianie

## Licencja

Projekt udostępniony na licencji [MIT](LICENSE).
