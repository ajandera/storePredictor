# storePredictor

![storePredictor](https://github.com/ajandera/storePredictor/blob/main/frontend/public/sp_logo.svg?raw=true)

<code><img width="50" src="https://github.com/marwin1991/profile-technology-icons/assets/136815194/ebd92b15-970a-45b8-8c4c-0ecf69b17cdc" alt="Nuxt 4" title="Nuxt 4"/></code>
<code><img width="50" src="https://user-images.githubusercontent.com/25181517/192149581-88194d20-1a37-4be8-8801-5dc0017ffbbe.png" alt="Go 1.27" title="Go 1.27"/></code>
<code><img width="50" src="https://github.com/marwin1991/profile-technology-icons/assets/136815194/50342602-8025-4030-b492-550f2eaa4073" alt="RabbitMQ" title="RabbitMQ"/></code>
<code><img width="50" src="https://user-images.githubusercontent.com/25181517/117208740-bfb78400-adf5-11eb-97bb-09072b6bedfc.png" alt="PostgreSQL" title="PostgreSQL"/></code>
<code><img width="50" src="https://user-images.githubusercontent.com/25181517/117207330-263ba280-adf4-11eb-9b97-0ac5b40bc3be.png" alt="Docker" title="Docker"/></code>

Predictive analytics open-source platform for e-commerce stores.

## Table of Contents

1. [Introduction](#introduction)
2. [Features](#features)
3. [Architecture & Tech Stack](#architecture--tech-stack)
4. [Installation](#installation)
5. [Configuration](#configuration)
6. [Usage & Testing](#usage--testing)
7. [Contributing](#contributing)
8. [License](#license)

## Introduction

Open-source version of the **storePredictor** platform to track customer behavior in online stores and generate AI-driven cashflow, visitor, order, and inventory predictions with a clean dashboard UI. Built with **Go 1.27** microservices and a **Nuxt 4** (Vue 3 + Vuetify 3) frontend.

## Features

- Track customers without cookies
- Predict customer path through an online store
- Track goals and custom parameters
- AI predictions of cashflow, orders, and visitors
- AI predictions of stock needs per product and automated supplier ordering
- PDF & Excel report generation and sharing
- Multi-user tenant accounts (`Admin` / `Viewer` roles) and multi-language UI (`en`, `cz`, `sk`, `de`, `pl`, `ro`, `hu`)

## Architecture & Tech Stack

- **Backend Services (Go 1.27 / `go1.27.3`)**:
  - `api/` (`:9999` -> `:8888`): REST API (`gorilla/mux`), JWT authentication (`access`, `refresh`, and `restore` token claims), tenant & store ownership authorization, PDF/Excel report generation, and AI assistant endpoint.
  - `parser/`: Worker service consuming XML product feeds from RabbitMQ.
  - `parser-producer/`: Scheduled producer queuing store XML feeds for parsing.
  - `prediction/`: Worker service computing store and product predictions into InfluxDB.
  - `prediction-producer/`: Producer scheduling prediction jobs into RabbitMQ.
- **Frontend (`frontend/`)**:
  - **Nuxt 4** (`^4.6.2`), **Vue 3** (`^3.5`), **Vuetify 3** (`^3.8`), **Vite 8**, **`@nuxtjs/i18n`** (`^9.5`), **ApexCharts**, and **Mermaid**.
- **Infrastructure (`docker/`)**:
  - PostgreSQL (`clientsData` & `clientsInformation`), InfluxDB (time-series predictions), RabbitMQ (job queue), Adminer (`:8080`).

## Installation

1. Install Docker Desktop / Docker Engine from [docs.docker.com/get-docker](https://docs.docker.com/get-docker/).
2. Create `docker/.env` with your own secrets (it is gitignored), then start the backend services and databases from the `docker` directory:

   ```bash
   cd docker
   cp .env.example .env   # replace every "change-me" value, e.g. with `openssl rand -hex 32`
   docker compose up --build
   ```

3. Install dependencies and start the Nuxt 4 frontend in `frontend`:

   ```bash
   cd ../frontend
   npm install
   npm run dev
   ```

## Configuration

### Backend (`docker/.env`)
All secrets are read from `docker/.env` (template: `docker/.env.example`). Never commit real values.
- `POSTGRES_USER`, `POSTGRES_PASSWORD`: PostgreSQL credentials (both databases).
- `RABBIT_USER`, `RABBIT_PASS`, `RABBIT_ERLANG_COOKIE`: RabbitMQ credentials.
- `INFLUX_USERNAME`, `INFLUX_PASSWORD`, `INFLUX_TOKEN`: InfluxDB credentials. The admin token is created on the first start with an empty volume.
- `JWT_SECRET`: at least 32 random characters, used to sign `access`, `refresh` and `restore` tokens. The API refuses to start without it.
- `CORS_ALLOWED_ORIGINS`: comma separated origins allowed to call the dashboard API from a browser (e.g. `https://my.storepredictor.com`). Public tracking endpoints (`/visitors`, `/orders`, `/token`) accept any origin.
- `TRUST_PROXY`: set to `true` only when the API runs behind a reverse proxy that sets `X-Real-Ip` / `X-Forwarded-For` (used for rate limiting).
- `SMTP_URL`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`: SMTP settings for password resets, supplier orders and shared reports. `SMTP_INSECURE_SKIP_VERIFY=true` disables TLS certificate checks (testing only).
- `API_DOC`: `true` enables Swagger UI at `/swagger/`. Keep it disabled in production.

Security notes:
- Login, registration, password reset, account lookup and `/ask` are rate limited per client IP. Emails are limited per account.
- Generated reports are downloadable from `/files/<random name>` for one hour, then deleted.
- Supplier orders can only be emailed to suppliers registered for the caller's own stores.

### Background jobs
- `parser-producer` and `prediction-producer` queue jobs once at start and then every day at `PARSER_SCHEDULE_AT` / `PREDICTION_SCHEDULE_AT` (`HH:MM` in `TZ`). Set `RUN_ONCE=true` to run once and exit, e.g. from an external cron.
- The prediction worker acknowledges a job only after it is finished. A job that fails because of a temporary error (e.g. InfluxDB unavailable) is retried up to 3 times. Invalid jobs and jobs that still fail after the retries are discarded and logged.
- To keep discarded jobs for inspection, add a dead-letter policy in RabbitMQ (this does not need the queues to be re-created):

  ```bash
  docker exec sp_rabbit rabbitmqctl set_policy dead-letter "^(prediction|parser)$" \
    '{"dead-letter-exchange":"","dead-letter-routing-key":"failed-jobs"}' --apply-to queues
  docker exec sp_rabbit rabbitmqadmin declare queue name=failed-jobs durable=true
  ```
- `PREDICTION_HISTORY_DAYS` (default 91) sets how many days of history the forecasting models use.

### Frontend (`frontend/.env`)
Copy `frontend/env.example` to `frontend/.env`:

```env
API=http://localhost:9999/v1/
NUXT_PUBLIC_API=http://localhost:9999/v1/
```

## Usage & Testing

- Navigate to `http://localhost:3000` to open the web application.
- Register your first account on `/signup` (or `/sign`) and log in.
- Run backend unit tests and static analysis across services:

  ```bash
  cd api/src && go vet ./... && go test ./...
  ```

- Build or statically generate the Nuxt 4 frontend for production:

  ```bash
  cd frontend
  npm run build
  npm run generate
  ```

## Contributing

We welcome contributions to storePredictor! Here are some guidelines to help you get started:

### How to Contribute

1. **Fork the repository**: Click the "Fork" button at the top of this repository page to create a copy of the repository on your own GitHub account.

2. **Clone your fork**: Clone the forked repository to your local machine.

    ```bash
    git clone https://github.com/your-username/storePredictor.git
    cd storePredictor
    ```

3. **Create a branch**: Create a new branch for your feature or bugfix.

    ```bash
    git checkout -b my-feature-branch
    ```

4. **Make your changes**: Make the necessary changes to the codebase.

5. **Commit your changes**: Commit your changes with a descriptive commit message.

    ```bash
    git add .
    git commit -m "Add some feature"
    ```

6. **Push to your fork**: Push your changes to your forked repository.

    ```bash
    git push origin my-feature-branch
    ```

7. **Open a Pull Request**: Go to the original repository and open a Pull Request from your forked repository. Provide a clear and descriptive title and description for your Pull Request.

### Code Style

- Follow the existing code style and conventions.
- Write clear and concise commit messages.
- Include comments where necessary to explain your code.

### Reporting Issues

If you find a bug or have a feature request, please open an issue on GitHub. Before opening a new issue, please check if there is an existing issue related to your bug or feature request.

1. Go to the [Issues](https://github.com/ajandera/storePredictor/issues) section of the repository.
2. Click on the "New Issue" button.
3. Provide a clear and descriptive title and detailed information about the issue.

### Pull Request Guidelines

- Ensure that your changes pass all existing tests and add new tests if necessary.
- Keep Pull Requests small and focused. If your contribution is too large, consider breaking it into smaller chunks.
- Include screenshots or animated GIFs if your changes affect the user interface.
- Be responsive to feedback and be prepared to make adjustments to your code.

### Code of Conduct

By participating in this project, you agree to abide by the [Code of Conduct](CODE_OF_CONDUCT.md).

Thank you for contributing to our project!

## License

This project is licensed under the terms of the [License](licence.md).

## Contact

Ales Jandera — ales@storepredictor.com

Use the Slack [workspace](https://storepredictor.slack.com) for communication if you are open to collaboration.
