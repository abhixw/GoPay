# Deploying GoPay to Google Cloud

This guide deploys GoPay to Cloud Run with a Cloud SQL database. Run the commands in order, in one terminal, from the repository root.

## Status

**GoPay is not deployed on Google Cloud.** Nothing below has run against a real project.

| Part | Works locally | Prepared for GCP | Deployed on GCP |
| --- | --- | --- | --- |
| Go server in a container | Yes. The `amd64` image was also run with Cloud Run's memory limit | Commands | **No** |
| PostgreSQL | Yes, version 18 | Cloud SQL commands. Its socket-style connection was tested with a local PostgreSQL | **No** |
| Migrations | Yes | Cloud Run job commands | **No** |
| Docker images | Yes | Artifact Registry commands | **No** |
| Secrets | From `.env` | Secret Manager and IAM commands | **No** |
| Logs | JSON on standard output, in Cloud Logging's format | Automatic on Cloud Run | **No** |
| Release from GitHub | | [Workflow](../.github/workflows/deploy.yml), never run | **No** |
| Redis | Yes | Memorystore is optional and **not planned at first** | **No** |

The `gcloud` commands were checked for valid syntax only. Permissions, quotas and networking can be tested only in a real project.

## Architecture

```mermaid
flowchart TB
    client([Client]) -->|HTTPS| run
    subgraph gh [GitHub]
        actions["GitHub Actions<br/>tests, then a manual release"]
    end
    subgraph gcp [Google Cloud project]
        ar["Artifact Registry<br/>Docker images"]
        run["Cloud Run service<br/>gopay"]
        job["Cloud Run job<br/>gopay-migrate"]
        sql[("Cloud SQL<br/>PostgreSQL")]
        sm["Secret Manager<br/>JWT secret, database password"]
        log["Cloud Logging"]
    end
    actions -->|pushes an image| ar
    actions -->|runs migrations| job
    actions -->|releases| run
    ar -->|image| run
    ar -->|image| job
    run -->|encrypted socket| sql
    job -->|encrypted socket| sql
    sm -->|environment variables| run
    sm -->|database password| job
    run -->|JSON logs| log
    job -->|logs| log
```

| Service | Role |
| --- | --- |
| Cloud Run service | Runs the container behind HTTPS. Each instance takes up to 40 requests at once. It starts from zero to two instances as needed |
| Cloud Run job | Runs the migrations once per release, before the new version gets traffic |
| Cloud SQL | Managed PostgreSQL with daily backups. Cloud Run connects through a socket under `/cloudsql`, which checks IAM permissions and encrypts the connection |
| Artifact Registry | Stores one image per commit, tagged with its commit ID |
| Secret Manager | Holds the JWT secret and database password. Cloud Run passes them to the container as environment variables |
| Cloud Logging | Collects what the app writes to standard output. `severity` and `message` are fields it understands |
| Memorystore for Redis | Not part of this deployment. [Optional](#optional-memorystore-for-redis), and it would cost more than everything else together |

## Cost

Prices in US dollars for Mumbai (`asia-south1`), from Google's pricing pages in December 2026. Check the [calculator](https://cloud.google.com/products/calculator) before you start.

| Item | Per month |
| --- | --- |
| Cloud SQL `db-f1-micro`, always running | $9.20 |
| Cloud SQL storage, 10 GiB SSD | $2.04 |
| Cloud SQL backups, $0.096 per GiB used | under $1 at first |
| Cloud Run, light use | $0 within the free tier |
| Artifact Registry | $0 up to 0.5 GiB, then $0.10 per GiB |
| Secret Manager, 2 secrets | $0 (6 versions are free) |
| Cloud Logging | $0 at this volume |
| **Total** | **about $12** |
| Optional: Memorystore, 1 GiB Basic | **+$45.99** |

- New Google Cloud customers get $300 in free credit.
- **Stopping the database saves almost nothing.** Google charges $8.76 a month for the IP address of a stopped instance. To stop paying, [delete it](#delete-everything).
- `db-f1-micro` has a shared CPU and no SLA. It suits a demo. For real use, choose at least a 1 vCPU, 3.75 GiB instance, about $59 a month plus storage.

## 1. Sign in and choose a project

You need a Google account and a billing account. Install the CLI first: `brew install --cask gcloud-cli`.

```sh
gcloud auth login
gcloud billing accounts list
```

Set these values. The project ID must be unique across all of Google Cloud.

```sh
export PROJECT_ID=gopay-CHANGE-ME
export BILLING_ACCOUNT=XXXXXX-XXXXXX-XXXXXX
export REGION=asia-south1
export REPO=gopay
export DB_INSTANCE=gopay-db
export RUN_SA=gopay-run@$PROJECT_ID.iam.gserviceaccount.com
export MIGRATE_SA=gopay-migrate@$PROJECT_ID.iam.gserviceaccount.com
export CONNECTION=$PROJECT_ID:$REGION:$DB_INSTANCE
```

```sh
gcloud projects create $PROJECT_ID
gcloud config set project $PROJECT_ID
gcloud billing projects link $PROJECT_ID --billing-account=$BILLING_ACCOUNT

gcloud services enable run.googleapis.com sqladmin.googleapis.com \
  artifactregistry.googleapis.com secretmanager.googleapis.com \
  iam.googleapis.com logging.googleapis.com billingbudgets.googleapis.com
```

Create a budget that emails you. It warns you but **does not stop spending**. The amount is in your billing account's currency.

```sh
export BUDGET=20
gcloud billing budgets create --billing-account=$BILLING_ACCOUNT \
  --display-name=gopay --budget-amount=$BUDGET \
  --filter-projects=projects/$PROJECT_ID \
  --threshold-rule=percent=0.5 --threshold-rule=percent=1.0
```

## 2. Service accounts

The app and the migrations each get their own identity, which starts with no permissions. Neither uses a key file.

```sh
gcloud iam service-accounts create gopay-run --display-name="GoPay API"
gcloud iam service-accounts create gopay-migrate --display-name="GoPay migrations"

for SA in $RUN_SA $MIGRATE_SA; do
  gcloud projects add-iam-policy-binding $PROJECT_ID \
    --member=serviceAccount:$SA --role=roles/cloudsql.client --condition=None
done
```

| Identity | Can do |
| --- | --- |
| `gopay-run` | Connect to Cloud SQL; read the JWT secret and database password |
| `gopay-migrate` | Connect to Cloud SQL; read the database password only |

## 3. Secrets

The values are generated here and sent straight to Secret Manager. They are never printed or written to a file.

```sh
openssl rand -hex 32 | tr -d '\n' | gcloud secrets create gopay-jwt-secret \
  --replication-policy=automatic --data-file=-
openssl rand -hex 24 | tr -d '\n' | gcloud secrets create gopay-db-password \
  --replication-policy=automatic --data-file=-

gcloud secrets add-iam-policy-binding gopay-jwt-secret \
  --member=serviceAccount:$RUN_SA --role=roles/secretmanager.secretAccessor
for SA in $RUN_SA $MIGRATE_SA; do
  gcloud secrets add-iam-policy-binding gopay-db-password \
    --member=serviceAccount:$SA --role=roles/secretmanager.secretAccessor
done
```

## 4. Database

**Charges start here.** Creating the instance takes several minutes.

```sh
gcloud sql instances create $DB_INSTANCE \
  --database-version=POSTGRES_18 --edition=enterprise --tier=db-f1-micro \
  --region=$REGION --availability-type=zonal \
  --storage-type=SSD --storage-size=10 --no-storage-auto-increase \
  --backup-start-time=20:00 --retained-backups-count=7 \
  --connector-enforcement=REQUIRED --deletion-protection

gcloud sql databases create gopay --instance=$DB_INSTANCE
gcloud sql users create gopay --instance=$DB_INSTANCE \
  --password="$(gcloud secrets versions access 1 --secret=gopay-db-password)"
```

The instance has a public IP address, but no network is allowed to use it. `--connector-enforcement=REQUIRED` accepts only Google's connectors, which check IAM permissions and encrypt the connection. Cloud Run has one built in and offers it to the container as a socket under `/cloudsql`.

## 5. Build and push the image

Cloud Run needs an `amd64` image. Tagging it with the commit shows exactly what is running.

```sh
gcloud artifacts repositories create $REPO --repository-format=docker \
  --location=$REGION --disable-vulnerability-scanning
gcloud auth configure-docker $REGION-docker.pkg.dev --quiet

export IMAGE=$REGION-docker.pkg.dev/$PROJECT_ID/$REPO/api:$(git rev-parse --short HEAD)
docker build --platform linux/amd64 --provenance=false -t $IMAGE .
docker push $IMAGE
```

Scanning is off because it is charged per image. `govulncheck ./...` checks the Go code for free.

## 6. Run the migrations

```sh
gcloud run jobs deploy gopay-migrate --image=$IMAGE --region=$REGION \
  --service-account=$MIGRATE_SA --set-cloudsql-instances=$CONNECTION \
  --command=/app/migrate --args=up --max-retries=0 --task-timeout=5m \
  --set-env-vars="DATABASE_URL=postgres://gopay@/gopay?host=/cloudsql/$CONNECTION,DB_MAX_CONNS=2,DB_MIN_CONNS=0" \
  --set-secrets=PGPASSWORD=gopay-db-password:1

gcloud run jobs execute gopay-migrate --region=$REGION --wait
```

Continue only if this succeeds.

## 7. Deploy the service

The first deployment is private, so you can test it before anyone else can reach it.

```sh
gcloud run deploy gopay --image=$IMAGE --region=$REGION \
  --service-account=$RUN_SA --set-cloudsql-instances=$CONNECTION \
  --no-allow-unauthenticated \
  --cpu=1 --memory=256Mi --concurrency=40 --min-instances=0 --max-instances=2 --timeout=30s \
  --set-env-vars="APP_ENV=production,SHUTDOWN_TIMEOUT=8s,DB_MAX_CONNS=4,DB_MIN_CONNS=0,DATABASE_URL=postgres://gopay@/gopay?host=/cloudsql/$CONNECTION" \
  --set-secrets=JWT_SECRET=gopay-jwt-secret:1,PGPASSWORD=gopay-db-password:1 \
  --startup-probe=httpGet.path=/ready,httpGet.port=8080,periodSeconds=3,timeoutSeconds=3,failureThreshold=10 \
  --liveness-probe=httpGet.path=/health,httpGet.port=8080,periodSeconds=30,timeoutSeconds=3,failureThreshold=3
```

| Setting | Reason |
| --- | --- |
| `DB_MAX_CONNS=4`, `--max-instances=2` | `db-f1-micro` allows only about 25 connections, and two versions overlap during a release |
| `SHUTDOWN_TIMEOUT=8s` | Cloud Run kills a container 10 seconds after asking it to stop |
| Startup probe `/ready` | Sends traffic only once the database is reachable |
| Liveness probe `/health` | Restarts a stuck process, but not because the database is down |
| Secret version `1`, not `latest` | An old version of the service keeps the secrets it was tested with |

## 8. Verify

While the service is private, Google checks `X-Serverless-Authorization`. That leaves `Authorization` free for GoPay's own tokens.

```sh
export URL=$(gcloud run services describe gopay --region=$REGION --format='value(status.url)')
api() { curl -sS -w '\n%{http_code}\n' -H "X-Serverless-Authorization: Bearer $(gcloud auth print-identity-token)" "$@"; }

api $URL/ready
api $URL/api/v1/auth/register -d '{"email":"a@example.com","full_name":"Asha","password":"correct horse battery"}'
api $URL/api/v1/auth/login -d '{"email":"a@example.com","password":"correct horse battery"}'
```

Expect 200, 201 and 200. Then, with the `access_token` from the last response:

```sh
export TOKEN=PASTE-ACCESS-TOKEN
api $URL/api/v1/wallet/balance -H "Authorization: Bearer $TOKEN"
```

To open a database shell, for example to add test money, run Google's proxy in a second terminal with the same variables set:

```sh
brew install cloud-sql-proxy
gcloud auth application-default login
cloud-sql-proxy --port 6543 $CONNECTION
```

Then in the first terminal:

```sh
PGPASSWORD="$(gcloud secrets versions access 1 --secret=gopay-db-password)" \
  psql "host=127.0.0.1 port=6543 user=gopay dbname=gopay" \
  -v email=a@example.com -v amount=100000 -f docs/dev-deposit.sql
```

## 9. Make it public

**GoPay has no rate limiting yet**, so anyone could guess passwords without limit. Add that first for anything beyond a short demo. `--max-instances` limits what abuse can cost.

```sh
gcloud run services add-iam-policy-binding gopay --region=$REGION \
  --member=allUsers --role=roles/run.invoker
curl -i $URL/ready
```

To make it private again:

```sh
gcloud run services remove-iam-policy-binding gopay --region=$REGION \
  --member=allUsers --role=roles/run.invoker
```

## Logs

```sh
gcloud run services logs read gopay --region=$REGION --limit=50

gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="gopay" AND severity>=ERROR' \
  --freshness=1h --limit=20 --format='table(timestamp,severity,jsonPayload.message,jsonPayload.error)'

gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="gopay-migrate"' \
  --freshness=1d --limit=50 --format='value(timestamp,textPayload)'
```

## Release a new version

Deploy the new version without traffic, test it, then switch over.

```sh
export IMAGE=$REGION-docker.pkg.dev/$PROJECT_ID/$REPO/api:$(git rev-parse --short HEAD)
docker build --platform linux/amd64 --provenance=false -t $IMAGE .
docker push $IMAGE

gcloud run jobs update gopay-migrate --image=$IMAGE --region=$REGION
gcloud run jobs execute gopay-migrate --region=$REGION --wait

gcloud run deploy gopay --image=$IMAGE --region=$REGION --no-traffic --tag=candidate
gcloud run services describe gopay --region=$REGION --format='yaml(status.traffic)'
```

Test the `candidate` URL that the last command shows, then:

```sh
gcloud run services update-traffic gopay --region=$REGION --to-latest
```

## Automate releases

`.github/workflows/deploy.yml` does the steps above from GitHub, after running all CI checks on the same commit. It runs only when you start it. Finish steps 1 to 7 first, because it updates an existing service.

No key is stored in GitHub. Google instead checks a short-lived token that proves the request comes from this repository's `main` branch and its `production` environment (Workload Identity Federation).

In GitHub, first create an environment named `production` under *Settings > Environments*, and add yourself as a required reviewer. Every release then waits for your approval. Then create the identity:

```sh
export DEPLOY_SA=gopay-deploy@$PROJECT_ID.iam.gserviceaccount.com
export REPO_ID=1515647825  # github.com/abhixw/GoPay. A fork has its own: see api.github.com/repos/OWNER/NAME
export PROJECT_NUMBER=$(gcloud projects describe $PROJECT_ID --format='value(projectNumber)')

gcloud services enable iamcredentials.googleapis.com sts.googleapis.com
gcloud iam service-accounts create gopay-deploy --display-name="GoPay releases"

gcloud iam workload-identity-pools create github --location=global
gcloud iam workload-identity-pools providers create-oidc gopay \
  --location=global --workload-identity-pool=github \
  --issuer-uri=https://token.actions.githubusercontent.com \
  --attribute-mapping="google.subject=assertion.sub,attribute.repository_id=assertion.repository_id" \
  --attribute-condition="assertion.repository_id == '$REPO_ID' && assertion.ref == 'refs/heads/main' && assertion.environment == 'production'"

gcloud iam service-accounts add-iam-policy-binding $DEPLOY_SA \
  --role=roles/iam.workloadIdentityUser \
  --member="principalSet://iam.googleapis.com/projects/$PROJECT_NUMBER/locations/global/workloadIdentityPools/github/attribute.repository_id/$REPO_ID"
```

Give it only what a release needs. It cannot read the secrets, but it can release code that does, so protect the `main` branch.

```sh
gcloud projects add-iam-policy-binding $PROJECT_ID \
  --member=serviceAccount:$DEPLOY_SA --role=roles/run.developer --condition=None
gcloud artifacts repositories add-iam-policy-binding $REPO --location=$REGION \
  --member=serviceAccount:$DEPLOY_SA --role=roles/artifactregistry.writer
for SA in $RUN_SA $MIGRATE_SA; do
  gcloud iam service-accounts add-iam-policy-binding $SA \
    --member=serviceAccount:$DEPLOY_SA --role=roles/iam.serviceAccountUser
done
```

Under *Settings > Secrets and variables > Actions > Variables*, add these. They are not secret.

| Variable | Value |
| --- | --- |
| `GCP_PROJECT_ID` | The value of `$PROJECT_ID` |
| `GCP_WIF_PROVIDER` | The output of `echo projects/$PROJECT_NUMBER/locations/global/workloadIdentityPools/github/providers/gopay` |
| `GCP_REGION` | Only if it is not `asia-south1` |

To release, open *Actions > Deploy > Run workflow*. If the new version does not become ready, the old one keeps all the traffic.

## Roll back

List the versions and send all traffic to the previous one. This takes seconds, because nothing is rebuilt.

```sh
gcloud run revisions list --service=gopay --region=$REGION
export GOOD_REVISION=gopay-00001-abc
gcloud run services update-traffic gopay --region=$REGION --to-revisions=$GOOD_REVISION=100
```

Traffic stays on that version until you run `--to-latest` again.

**The database does not roll back with the app.** Every migration must therefore still work with the previous version. For example, add a column in one release and stop using the old one in the next. Do not run `migrate down` in production, because it can delete data. To recover lost data, restore a backup. **This overwrites the current database:**

```sh
gcloud sql backups list --instance=$DB_INSTANCE
export BACKUP_ID=1234567890
gcloud sql backups restore $BACKUP_ID --restore-instance=$DB_INSTANCE
```

## Change a secret

Add a version, then deploy with its number. Changing the JWT secret signs everyone out.

```sh
openssl rand -hex 32 | tr -d '\n' | gcloud secrets versions add gopay-jwt-secret --data-file=-
gcloud run services update gopay --region=$REGION --update-secrets=JWT_SECRET=gopay-jwt-secret:2
```

## Optional: Memorystore for Redis

Not recommended at first. It would cost about four times as much as everything else together, and a balance read takes only a millisecond or two without it. GoPay works fully with `REDIS_URL` unset. Consider it when database load becomes a problem.

```sh
gcloud services enable redis.googleapis.com compute.googleapis.com
gcloud redis instances create gopay-cache --size=1 --region=$REGION \
  --tier=basic --network=default --enable-auth

export REDIS_HOST=$(gcloud redis instances describe gopay-cache --region=$REGION --format='value(host)')
printf 'redis://:%s@%s:6379/0' \
  "$(gcloud redis instances get-auth-string gopay-cache --region=$REGION --format='value(authString)')" "$REDIS_HOST" |
  gcloud secrets create gopay-redis-url --replication-policy=automatic --data-file=-
gcloud secrets add-iam-policy-binding gopay-redis-url \
  --member=serviceAccount:$RUN_SA --role=roles/secretmanager.secretAccessor

gcloud run services update gopay --region=$REGION \
  --network=default --subnet=default --vpc-egress=private-ranges-only \
  --update-secrets=REDIS_URL=gopay-redis-url:1
```

## Troubleshooting

These are typical causes, not problems seen in a real deployment. Start with the [logs](#logs).

| Problem | Likely cause and fix |
| --- | --- |
| The container failed to start or its startup probe failed | `/ready` never passed. The logs show which setting is wrong, or that the database is unreachable |
| `exec format error` | The image was built for the wrong processor. Build with `--platform linux/amd64` |
| Permission denied on a secret | The service account needs `secretAccessor` on that secret. Repeat [step 3](#3-secrets) |
| No socket under `/cloudsql`, or connection refused | `--set-cloudsql-instances` is missing, or the service account lacks `roles/cloudsql.client` |
| `password authentication failed` | The password in Secret Manager differs from the database user's |
| `remaining connection slots are reserved` | Too many connections. Lower `DB_MAX_CONNS` or `--max-instances` |
| 403 from Google on every request | The service is private. Use the `api` function in [step 8](#8-verify), or [make it public](#9-make-it-public) |
| `iam.serviceAccounts.actAs` denied | Whoever deploys needs `roles/iam.serviceAccountUser` on both service accounts |
| The release workflow is rejected when signing in | It must run from `main`, in the `production` environment, in the repository whose ID you configured |

## Delete everything

**This permanently deletes the database and its backups.** If you created the project only for GoPay, deleting it is the surest way to stop all charges:

```sh
gcloud projects delete $PROJECT_ID
```

To keep the project, delete the parts that cost money:

```sh
gcloud run services delete gopay --region=$REGION
gcloud run jobs delete gopay-migrate --region=$REGION
gcloud sql instances patch $DB_INSTANCE --no-deletion-protection
gcloud sql instances delete $DB_INSTANCE
gcloud artifacts repositories delete $REPO --location=$REGION
```
