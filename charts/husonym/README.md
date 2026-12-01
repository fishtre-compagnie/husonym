# husonym

A Helm chart for Husonym that contains the api, app, and worker

**Homepage:** <https://www.husonym.com>

## Source Code

* <https://github.com/fishtre-compagnie/husonym>

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| file://../../backend/charts/api | api | v0 |
| file://../../frontend/apps/web/charts/app | app | v0 |
| file://../../worker/charts/worker | worker | v0 |

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| global.presidio.enabled | bool | `false` | Run the French Presidio analyzer beside the API, and point the API at it for the content scan of the columns. Without it, the scan reads column names only. |
| api.enabled | bool | `true` | Enable or Disable Husonym Api |
| app.enabled | bool | `true` | Enable or Disable Husonym App |
| presidio.image.pullPolicy | string | `nil` | Overrides the default K8s pull policy |
| presidio.image.repository | string | `"ghcr.io/fishtre-compagnie/husonym/presidio"` | The Presidio image, published with the others |
| presidio.image.tag | string | `nil` | Overrides the image tag whose default is the chart appVersion |
| presidio.imagePullSecrets | list | `[]` | Image pull secrets of the Presidio pod |
| presidio.nodeSelector | object | `{}` | Node selector of the Presidio pod |
| presidio.podLabels | object | `{}` | Extra labels of the Presidio pod, for network policies for instance |
| presidio.port | int | `3000` | Port of the analyzer |
| presidio.replicas | int | `1` | Number of Presidio pods |
| presidio.resources | object | `{"limits":{"cpu":"2","memory":"2Gi"},"requests":{"cpu":"250m","memory":"1280Mi"}}` | Resources of the Presidio pod: 1.12 GiB measured after start for one process |
| presidio.tolerations | list | `[]` | Tolerations of the Presidio pod |
| presidio.workers | int | `1` | Gunicorn processes per pod: each one holds its own copy of the models |
| worker.enabled | bool | `true` | Enable or Disable Husonym Worker |
| api.aiProvider.allowPrivate | bool | `false` | Let an account's AI provider be reached over plain http or at a private address, for a model served on the deployment's own network (Ollama, vLLM). By default it must be https, at an address on the internet. |
| api.auth.accountIssuerAllowPrivate | bool | `false` | Let an account declare an identity provider over plain http or at a private address. By default an account's provider must be reached over https, at an address on the internet, since this deployment fetches what it publishes. For a deployment whose providers live on its own network. Set the same on the app. |
| api.auth.api.baseUrl | string | `nil` | The base url to the auth service's admin url |
| api.auth.api.clientId | string | `nil` | The service account client id |
| api.auth.api.clientSecret | string | `nil` | The service account client secret |
| api.auth.api.provider | string | `nil` | The provider that should be used. Supported types are auth0 and keycloak. Default is keycloak |
| api.auth.audience | string | `nil` | The audience that is expected to be present in the JWT aud claim |
| api.auth.baseUrl | string | `nil` | The base url of the auth server |
| api.auth.cliAudience | string | `nil` | The aud that is expected to be present when the CLI auths to the backend |
| api.auth.cliClientId | string | `nil` | The client id that the CLI will use to communicate with the backend for authentication (if auth is enabled) |
| api.auth.clientMap | string | `nil` | A map of clientId->clientSecret of allowed clients |
| api.auth.enabled | bool | `false` | Enable/Disable authentication |
| api.auth.workerApiKeys | list | `[]` | Keys the worker authenticates with, each of the form neo_wt_v1_<uuid v4>, the same one set as husonym.apiKey on the worker. Separated by commas. Required when auth is enabled: only the worker makes the calls that are its alone (the context of a run, the consistency key of an account). |
| api.autoscaling.behavior | string | `nil` | The behavior of the HPA autoscaler |
| api.autoscaling.enabled | bool | `false` | Whether or not to install the HPA autoscaler |
| api.autoscaling.maxReplicas | int | `4` | The maximum number of replicas to scale to |
| api.autoscaling.minReplicas | int | `1` | The minimum amount of replicas to have running |
| api.autoscaling.targetCPUUtilizationPercentage | int | `80` | The CPU % utilization to begin a scale up |
| api.connections.allowServerIdentity | bool | `false` | Lets a cloud connection act with the server's own cloud identity: an AWS connection without keys, with a profile or with the EC2 role, a GCS connection without a service account. Only for a deployment serving a single party: with several accounts, one would reach what the server reaches. Set the same on the API and the worker. |
| api.containerPort | int | `8080` | The container port |
| api.datadog.enabled | bool | `false` | Whether or not to apply the default Datadog annotations/labels to the deployment |
| api.db.disableSsl | bool | `false` | Whether or not to disable SSL when connecting to the database |
| api.db.host | string | `nil` | The database hostname |
| api.db.name | string | `nil` | The name of the database to connect to |
| api.db.options | string | `nil` | Extra database options that will be appended to the query string |
| api.db.password | string | `nil` | The username's password for authentication |
| api.db.port | int | `5432` | The database port |
| api.db.username | string | `nil` | The username that will be used for authentication |
| api.deploymentAnnotations | object | `{}` | Provide a map of deployment annotations that will be attached to the deployment's annotations |
| api.ee.license | string | `nil` | Husonym License Key |
| api.extraEnvVars | list | `[]` | Provide extra environment variables that will be applied to the deployment's user-container. |
| api.fullnameOverride | string | `nil` | Fully overrides the chart name |
| api.host | string | `"0.0.0.0"` | Sets the host that the backend will listen on. 0.0.0.0 is common for Kubernetes workloads. |
| api.husonymEnv | string | `nil` | Adds a special tag to the logging to determine what environment is running |
| api.image.pullPolicy | string | `nil` | Overrides the default K8s pull policy |
| api.image.repository | string | `"ghcr.io/fishtre-compagnie/husonym/api"` | The default image repository |
| api.image.tag | string | `nil` | Overrides the image tag whose default is the chart appVersion |
| api.imagePullSecrets | list | `[]` | Define a list of image pull secrets that will be used by the deployment |
| api.ingress.enabled | bool | `false` | Enable this if using K8s ingress to expose the backend to the internet |
| api.istio.enabled | bool | `false` | Whether or not to apply the default istio annotations/labels to the deployment |
| api.kubernetes.enabled | bool | `true` | Whether or not this is kubernetes (should always be true) |
| api.kubernetes.namespace | string | `nil` | Falls back to the helm release namespace |
| api.kubernetes.workerAppName | string | `"husonym-worker"` | Corresponds with the app label that is present on the worker pod |
| api.migrations.db.disableSsl | bool | `false` | Whether or not to disable SSL when connecting to the database |
| api.migrations.db.host | string | `nil` | The database hostname |
| api.migrations.db.migrationsTableName | string | `"husonym_api_schema_migrations"` | This is the tablename that will be created in the postgres "public" schema |
| api.migrations.db.migrationsTableQuoted | bool | `false` | Whether or not the tablename is quoted in the connection string |
| api.migrations.db.name | string | `nil` | The name of the database |
| api.migrations.db.options | string | `nil` | Extra database options that will be appended to the query string |
| api.migrations.db.password | string | `nil` | The username's password for authentication |
| api.migrations.db.port | int | `5432` | The database port |
| api.migrations.db.schemaDir | string | `"/migrations"` | The directory where the migrations are located. |
| api.migrations.db.username | string | `nil` | The username that will be used for authentication |
| api.migrations.enabled | bool | `true` | Whether or not the migrations init container will be added to the deployment |
| api.migrations.extraEnvVars | list | `[]` | Provide extra environment variables that will be applied to the migration init container. |
| api.nameOverride | string | `nil` | Override the name specified on the Chart, which defaults to .Chart.Name |
| api.nodeSelector | object | `{}` | Any node selectors that should be applied to the deployment |
| api.otel.enabled | bool | `false` | whether or not to enable open telemetry settings |
| api.otel.otlpPort | int | `4317` | Specifies the port that otel is listening on that the service will export metrics and traces to |
| api.podAnnotations | object | `{}` | Provide a map of pod annotations that will be attached to the deployment's pod template annotations |
| api.presidio.analyzerUrl | string | `nil` | URL of the analyzer. Left empty, the umbrella chart's own analyzer is used when it runs one (global.presidio.enabled); else the scan reads column names only. |
| api.presidio.defaultLanguage | string | `nil` | Language of the texts whose transformer names none (the French image: fr) |
| api.presidio.port | int | `3000` | Port of the umbrella chart's analyzer |
| api.protometrics.apiKey | string | `nil` | Optionally provide an API key if the prometheus service requires authentication |
| api.protometrics.enabled | bool | `false` | Will enable the metrics service proto |
| api.protometrics.url | string | `nil` | The url, will default to http://localhost:9090 if not provided. Should be a prometheus compliant API |
| api.resources.limits.cpu | string | `"500m"` | Sets the max CPU amount |
| api.resources.limits.memory | string | `"512Mi"` | Sets the max Memory amount |
| api.resources.requests.cpu | string | `"100m"` | Sets the CPU amount to be requested |
| api.resources.requests.memory | string | `"128Mi"` | Sets the Memory amount to be requested |
| api.runLogs.enabled | bool | `false` | Enable this if planning to surface logs within Husonym API and UI. |
| api.runLogs.lokiConfig.baseUrl | string | `nil` | The base url to the loki instance |
| api.runLogs.lokiConfig.keepLabels | string | `nil` | List format. |
| api.runLogs.lokiConfig.labelsQuery | string | `nil` | LogQL labels query (without the {} as those are provided by the system) |
| api.runLogs.podConfig.workerAppName | string | `"husonym-worker"` | Corresponds to the app label that is present on the worker pod that will be used to surface logs |
| api.runLogs.podConfig.workerNamespace | string | `nil` | The namespace the worker lives in |
| api.runLogs.type | string | `"k8s-pods"` | Possible values: k8s-pods, loki |
| api.serviceAccount.annotations | object | `{}` | Specify annotations here that will be attached to the service account. Useful for specifying role information or other tagging depending on environment. |
| api.serviceAccount.create | bool | `true` | Specifies whether a service account should be created |
| api.serviceAccount.name | string | `nil` | The name of the service account to use. If namenot set and create is true, a name is generated using fullname template |
| api.servicePort | int | `80` | The K8s service port |
| api.shutdownTimeoutSeconds | string | `nil` | Not currently used |
| api.sidecarContainers | list | `[]` | Provide sidecars that will be appended directly to the deployment next to the user-container |
| api.temporal.certificate.certContents | string | `nil` | The full contents of the certificate. Provide this or the certFilePath, not both. |
| api.temporal.certificate.certFilePath | string | `nil` | The location of the certificate file |
| api.temporal.certificate.keyContents | string | `nil` | The full contents of the key. Provide this or the keyFilePath, not both. |
| api.temporal.certificate.keyFilePath | string | `nil` | The location of the certificate key file |
| api.temporal.defaultNamespace | string | `nil` | If not provided, falls back to hardcoded default value |
| api.temporal.defaultSyncJobQueue | string | `nil` | If not provided, falls back to hardcoded default value |
| api.temporal.url | string | `"temporal.temporal:7233"` | The default value based on how Temporal manifests are by default configured. Change this based on your temporal configuration |
| api.terminationGracePeriodSeconds | string | `nil` | The amount of time in seconds to wait for the pod to shut down when a termination event has occurred. |
| api.tolerations | list | `[]` | Any tolerations that should be applied to the deployment |
| api.updateStrategy | string | `nil` | The strategy to use when rolling out new replicas |
| api.usageReport.diagnostics | bool | `true` | Whether the usage report of the instance describes the instance beyond its identification, its version and its number of sources: how it is installed and configured, and counts of what it holds and runs. Set to false to leave that part out (sets HUSONYM_TELEMETRY_DIAGNOSTICS=false). |
| api.usageReport.mode | string | `""` | What the instance does with its usage report: sends it daily as the license provides (default, empty), keeps it for a report file (`offline`), or keeps it (`off`). Sets HUSONYM_TELEMETRY. |
| api.volumeMounts | list | `[]` | Volumes that will be mounted to the deployment |
| api.volumes | list | `[]` | Volumes that will be attached to the deployment |
| app.auth.accountIssuerAllowPrivate | bool | `false` | Let an account's identity provider be reached over plain http or at a private address. By default it must be reached over https, at an address on the internet. Set the same on the api. |
| app.auth.audience | string | `nil` | The audience that should be present in the JWT token |
| app.auth.clientId | string | `nil` | The client id that will be used by the app to retrieve user tokens |
| app.auth.clientSecret | string | `nil` | The client secret that will be used by the app |
| app.auth.enabled | bool | `false` | Enable/disable authentication |
| app.auth.issuer | string | `nil` | The issuer url. This is typically the base url of the auth service |
| app.auth.providerId | string | `nil` | The ID of the provider for your OIDC client. This can be anything |
| app.auth.providerName | string | `nil` | The display name of the provider |
| app.auth.scope | string | `nil` | The scopes that should be requested. Standard are "openid email profile offline_access" |
| app.auth.trustHost | bool | `true` | Whether or not to trust the external host (most likely want this to be true if running behind a load balancer) |
| app.containerPort | int | `3000` | The container port |
| app.datadog.enabled | bool | `false` | Whether or not to apply the default Datadog annotations/labels to the deployment |
| app.deploymentAnnotations | object | `{}` | Provide a map of deployment annotations that will be attached to the deployment's annotations |
| app.disableGcpCloudStorageConnections | bool | `false` | Feature flag that will disable GCP Cloud Storage Connections from being visible. Note: This only disables the new connections form and is a temporary flag until authentication in the multi-tenant environment is better understood. |
| app.enableRunLogs | bool | `false` | Feature flag that enables the frontend to show the run logs on the Run [id] page. only enable this if the backend has been configured to surface run logs. |
| app.extraEnvVars | list | `[]` | Provide extra environment variables that will be applied to the deployment. |
| app.fullnameOverride | string | `nil` | Fully overrides the chart name |
| app.host | string | `"0.0.0.0"` | Sets the host that the backend will listen on. 0.0.0.0 is common for Kubernetes workloads. |
| app.husonymApi.url | string | `"http://husonym-api"` | The URL to the Husonym API instance |
| app.husonymEnv | string | `nil` | Adds a special tag to the logging to determine what environment is running |
| app.image.pullPolicy | string | `nil` | Overrides the default K8s pull policy |
| app.image.repository | string | `"ghcr.io/fishtre-compagnie/husonym/app"` | The default image repository |
| app.image.tag | string | `nil` | Overrides the image tag whose default is the chart appVersion |
| app.imagePullSecrets | list | `[]` | Define a list of image pull secrets that will be used by the deployment |
| app.ingress.enabled | bool | `false` | Enable this if using K8s ingress to expose the backend to the internet |
| app.istio.enabled | bool | `false` | Whether or not to apply the default istio annotations/labels to the deployment |
| app.jobHooks.enabled | bool | `false` | Enables Job Hooks on the frontend. Note: creating or modifying a hook requires a valid license; existing hooks stay visible and removable without one |
| app.nameOverride | string | `nil` | Override the name specified on the Chart, which defaults to .Chart.Name |
| app.nextAuthSecret | string | `"This is an example"` | next-auth secret that is used to encrypt the session cookie |
| app.nextAuthUrl | string | `"http://localhost:3000"` | next-auth base url. Should be the public url for the application |
| app.nextPublic.appBaseUrl | string | `"http://localhost:3000"` | next public app base url. Should be the public url for the application |
| app.nodeSelector | object | `{}` | Any node selectors that should be applied to the deployment |
| app.otel.enabled | bool | `false` | whether or not to enable open telemetry settings |
| app.otel.otlpPort | int | `4317` | Specifies the port that otel is listening on that the service will export metrics and traces to |
| app.podAnnotations | object | `{}` | Provide a map of pod annotations that will be attached to the deployment's pod template annotations |
| app.resources.limits.cpu | string | `"500m"` | Sets the max CPU amount |
| app.resources.limits.memory | string | `"512Mi"` | Sets the max Memory amount |
| app.resources.requests.cpu | string | `"100m"` | Sets the CPU amount to be requested |
| app.resources.requests.memory | string | `"128Mi"` | Sets the Memory amount to be requested |
| app.serviceAccount.annotations | object | `{}` | Specify annotations here that will be attached to the service account. Useful for specifying role information or other tagging depending on environment. |
| app.serviceAccount.create | bool | `true` | Specifies whether a service account should be created |
| app.serviceAccount.name | string | `nil` | The name of the service account to use. If namenot set and create is true, a name is generated using fullname template |
| app.servicePort | int | `80` | The K8s service port |
| app.shutdownTimeoutSeconds | string | `nil` | Not currently used |
| app.sidecarContainers | list | `[]` | Provide sidecars that will be appended directly to the deployment next to the user-container |
| app.terminationGracePeriodSeconds | string | `nil` | The amount of time in seconds to wait for the pod to shut down when a termination event has occurred. |
| app.tolerations | list | `[]` | Any tolerations that should be applied to the deployment |
| app.updateStrategy | string | `nil` | The strategy to use when rolling out new replicas |
| worker.autoscaling.behavior | string | `nil` | The behavior of the HPA autoscaler |
| worker.autoscaling.enabled | bool | `false` | Whether or not to install the HPA autoscaler |
| worker.autoscaling.maxReplicas | int | `4` | The maximum number of replicas to scale to |
| worker.autoscaling.minReplicas | int | `1` | The minimum amount of replicas to have running |
| worker.autoscaling.targetCPUUtilizationPercentage | int | `80` | The CPU % utilization to begin a scale up |
| worker.connections.allowServerIdentity | bool | `false` | Lets a cloud connection act with the server's own cloud identity: an AWS connection without keys, with a profile or with the EC2 role, a GCS connection without a service account. Only for a deployment serving a single party: with several accounts, one would reach what the server reaches. Set the same on the API and the worker. |
| worker.containerPort | int | `8080` | The container port |
| worker.datadog.enabled | bool | `false` | Whether or not to apply the default Datadog annotations/labels to the deployment |
| worker.deploymentAnnotations | object | `{}` | Provide a map of deployment annotations that will be attached to the deployment's annotations |
| worker.extraEnvVars | list | `[]` | Provide extra environment variables that will be applied to the deployment. |
| worker.fullnameOverride | string | `nil` | Fully overrides the chart name |
| worker.host | string | `"0.0.0.0"` | Sets the host that the backend will listen on. 0.0.0.0 is common for Kubernetes workloads. |
| worker.husonym.apiKey | string | `nil` | The worker key the worker authenticates with, of the form neo_wt_v1_<uuid v4>: one of the keys allowed on the API (api.auth.workerApiKeys). Required if running the backend in auth-mode |
| worker.husonym.url | string | `"http://husonym-api"` | The url to the Husonym API instance |
| worker.husonymEnv | string | `nil` | Adds a special tag to the logging to determine what environment is running |
| worker.image.pullPolicy | string | `nil` | Overrides the default K8s pull policy |
| worker.image.repository | string | `"ghcr.io/fishtre-compagnie/husonym/worker"` | The default image repository |
| worker.image.tag | string | `nil` | Overrides the image tag whose default is the chart appVersion |
| worker.imagePullSecrets | list | `[]` | Define a list of image pull secrets that will be used by the deployment |
| worker.istio.enabled | bool | `false` | Whether or not to apply the default istio annotations/labels to the deployment |
| worker.nameOverride | string | `nil` | Override the name specified on the Chart, which defaults to .Chart.Name |
| worker.nodeSelector | object | `{}` | Any node selectors that should be applied to the deployment |
| worker.otel | object | `{"enabled":false,"otlpPort":4317}` | Will eventually allow sending traces. The worker does emit record-based metrics, but does not currently listen to otel.enabled. Must provide the OTEL_SDK_DISABLED=false environment variable separately today. |
| worker.podAnnotations | object | `{}` | Provide a map of pod annotations that will be attached to the deployment's pod template annotations |
| worker.redis.kind | string | `nil` | The kind of redis instance. simpke, cluster, failover |
| worker.redis.master | string | `nil` | Name of redis master when in failover mode |
| worker.redis.tls.clientCerts | list | `[]` | Client TLS Certificate files |
| worker.redis.tls.enableRenegotiation | bool | `false` | Whether to allow the remote server to repeatedly request renegotiation |
| worker.redis.tls.enabled | bool | `false` | Whether or not to enable redis tls |
| worker.redis.tls.rootCertAuthority | string | `nil` | Root certificate authority |
| worker.redis.tls.rootCertAuthorityFile | string | `nil` | Root certificate authority file location |
| worker.redis.tls.skipCertVerify | bool | `false` | Optionally skip cert verification |
| worker.redis.url | string | `nil` | The url to the redis instance that will be used for PK/FK transformation storage cache |
| worker.resources.limits.cpu | string | `"500m"` | Sets the max CPU amount |
| worker.resources.limits.memory | string | `"512Mi"` | Sets the max Memory amount |
| worker.resources.requests.cpu | string | `"100m"` | Sets the CPU amount to be requested |
| worker.resources.requests.memory | string | `"128Mi"` | Sets the Memory amount to be requested |
| worker.serviceAccount.annotations | object | `{}` | Specify annotations here that will be attached to the service account. Useful for specifying role information or other tagging depending on environment. |
| worker.serviceAccount.create | bool | `true` | Specifies whether a service account should be created |
| worker.serviceAccount.name | string | `nil` | The name of the service account to use. If namenot set and create is true, a name is generated using fullname template |
| worker.servicePort | int | `80` | The K8s service port |
| worker.shutdownTimeoutSeconds | string | `nil` | Not currently used |
| worker.sidecarContainers | list | `[]` | Provide sidecars that will be appended directly to the deployment next to the user-container |
| worker.tableSync.maxConcurrency | int | `3` | The number of tables to sync concurrently |
| worker.temporal.certificate.certContents | string | `nil` | The full contents of the certificate. Provide this or the certFilePath, not both. |
| worker.temporal.certificate.certFilePath | string | `nil` | The location of the certificate file |
| worker.temporal.certificate.keyContents | string | `nil` | The full contents of the key. Provide this or the keyFilePath, not both. |
| worker.temporal.certificate.keyFilePath | string | `nil` | The location of the certificate key file |
| worker.temporal.namespace | string | `nil` | If not provided, falls back to hardcoded default value |
| worker.temporal.taskQueue | string | `nil` | If not provided, falls back to hardcoded default value |
| worker.temporal.url | string | `"temporal.temporal:7233"` | The default value based on how Temporal manifests are by default configured. Change this based on your temporal configuration |
| worker.terminationGracePeriodSeconds | string | `nil` | The amount of time in seconds to wait for the pod to shut down when a termination event has occurred. |
| worker.tolerations | list | `[]` | Any tolerations that should be applied to the deployment |
| worker.updateStrategy | string | `nil` | The strategy to use when rolling out new replicas |
| worker.volumeMounts | list | `[]` | Volumes that will be mounted to the deployment |
| worker.volumes | list | `[]` | Volumes that will be attached to the deployment |
