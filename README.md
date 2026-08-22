# Remote Patient Monitoring System (Smart Healthcare)

Cloud-based remote patient monitoring project. Simulates a wearable device sending
vitals to a backend service that checks for out of range readings and raises alerts.
Built in Go, containerized with Docker, deployed with Kubernetes (tested on k3s
locally before moving to EKS).

## What's in here

- `rpm-service/` - the main backend. Recieves vitals over HTTP, stores them in
  memory, checks thresholds, serves a small dashboard.
- `wearable-simulator/` - fakes a wearable device, posts random vitals every few
  seconds, occasionally sends bad readings on purpose so you can see alerts fire.
- `k3s/` - kubernetes manifests to run this on a k3s cluster.
- `.github/workflows/ci-cd.yml` - builds, checks, and pushes images to docker hub
  automatically on push to main.

## Architecture

Rough flow of data:

```
wearable (simulated) --> rpm-service (REST API) --> in-memory store --> dashboard
                                     |
                                     +--> alert check --> alert history
```

For the actual course architecture diagram this maps onto AWS like this:

| This project              | AWS equivalent                          |
|----------------------------|------------------------------------------|
| wearable-simulator          | actual wearable device / AWS IoT Core   |
| HTTP POST to /vitals        | API Gateway in front of the service     |
| rpm-service                 | containerized service running on EKS    |
| in-memory map                | DynamoDB or Timestream (see note below) |
| alert list                   | SNS topic for notifications             |
| dashboard / logs              | CloudWatch for monitoring / dashboards  |
| k3s (local)                   | used to test the k8s manifests before deploying to EKS for real |

Basically: the wearable would talk to IoT Core, which forwards to API Gateway,
which hits our service running as pods on EKS instead of a local k3s cluster.
Storage right now is just an in memory map inside the pod which is obviously not
production ready (loses everything on restart, doesn't scale across replicas) -
that's called out as future work below, real version would use DynamoDB or
Timestream since this is time series data. Alerts would get pushed to an SNS
topic instead of just sitting in a list, and CloudWatch would handle the actual
monitoring/dashboards instead of our little HTML page.

k3s is used here just to develop and test the k8s manifests locally without
needing an actual AWS account running the whole time. Same yaml files (with an
updated storage backend) would apply pretty directly to EKS.

## Running locally

Needs docker + docker compose installed.

```
docker compose up --build
```

This builds both images and starts them. rpm-service listens on port 8080.
The simulator starts posting fake readings to it automatically, you don't need
to do anything else.

Open the dashboard:

```
http://localhost:8080
```

It refreshes every 5 seconds and shows latest vitals per patient plus alert
history. Wait 10-15 seconds and you should start seeing alerts show up since
the simulator sends bad readings on purpose sometimes.

API endpoints if you want to poke at it manually:

```
curl http://localhost:8080/health
curl http://localhost:8080/vitals/patient-001/latest
curl http://localhost:8080/alerts
```

To stop everything:

```
docker compose down
```

## Building and pushing to Docker Hub manually

(these are the commands to run + screenshot for the assignment)

Replace `yourusername` with your actual docker hub username everywhere below.

```
docker login

docker build -t yourusername/rpm-service:latest ./rpm-service
docker build -t yourusername/wearable-simulator:latest ./wearable-simulator

docker tag yourusername/rpm-service:latest yourusername/rpm-service:v1
docker tag yourusername/wearable-simulator:latest yourusername/wearable-simulator:v1

docker push yourusername/rpm-service:latest
docker push yourusername/rpm-service:v1
docker push yourusername/wearable-simulator:latest
docker push yourusername/wearable-simulator:v1
```

After this check your docker hub profile, both repos should be public and show
the tags you pushed. Screenshot that page.

## Deploying to k3s

Make sure you edit `k3s/deployment-rpm.yaml` and `k3s/deployment-simulator.yaml`
first and swap `YOUR_DOCKERHUB_USERNAME` for your actual username (has to match
what you pushed above), otherwise the pods won't find the image.

```
k3s kubectl apply -f k3s/
```

This applies the configmap, both deployments, the service, and the hpa all at
once since apply -f on a directory grabs everything in it.

Check status:

```
kubectl get pods,svc,hpa
```

You want to see rpm-service pods as Running with 2/2 ready (or however many
you set replicas to), the wearable-simulator pod Running, the rpm-service
Service showing a ClusterIP, and the HPA showing current/target cpu usage.
Screenshot this.

If pods are stuck in ImagePullBackOff its almost always the username in the
image field not matching what you actually pushed, double check that first.

### Accessing it from outside the cluster

Since rpm-service is only a ClusterIP by default you cant hit it directly from
your browser. Two easy ways to get to it for a screenshot:

Option 1, port forward (quickest):

```
kubectl port-forward svc/rpm-service 8080:8080
```

then open http://localhost:8080

Option 2, NodePort - change the service type in `service-rpm.yaml` from
ClusterIP to NodePort, reapply, then k3s will expose it on a random high port
on the node, `kubectl get svc rpm-service` will show you which one.

k3s also comes with Traefik built in as an ingress controller if you want to
set up a proper Ingress resource instead, but for a course project port-forward
or NodePort is way less setup and does the same job for screenshots.

## CI/CD pipeline

The workflow in `.github/workflows/ci-cd.yml` runs automatically whenever you
push to main. It:

1. checks out the code
2. sets up go, runs `go build` and `go vet` on both modules
3. logs into docker hub using repo secrets
4. builds and pushes both images tagged `latest` and with the commit sha
5. runs `kubectl apply --dry-run=client -f k3s/` to make sure the manifests
   are still valid yaml/schema before anything actually gets deployed

To get this working you need to add two secrets in your github repo settings
(Settings -> Secrets and variables -> Actions):

- `DOCKERHUB_USERNAME` - your docker hub username
- `DOCKERHUB_TOKEN` - an access token from docker hub (not your password,
  generate one under Account Settings -> Security -> New Access Token)

Once those are set, push to main and check the Actions tab. Screenshot the
green checkmark run with the steps expanded so you can see the build/push
steps succeeded.

## Evaluation

Tested this by running docker compose locally and watching the dashboard for
a couple minutes to confirm alerts show up correctly when the simulator sends
an out of range reading. Also manually posted a few readings with curl using
values right at the threshold boundaries (like heart rate exactly 120) to make
sure the > / < comparisons are doing what i think they're doing and not off
by one somewhere.

On the k8s side, confirmed the liveness/readiness probes work by checking pod
status stays Running and Ready over time, and that killing a pod (`kubectl
delete pod <name>`) results in a new one getting scheduled automatically since
it's managed by a Deployment. Didn't get a chance to properly load test the
HPA scaling behavior, that would be a good next step.

Known limitations:

- data is in memory only, restarting the pod loses everything. fine for a demo,
  not fine for real patient data obviously
- only one simulated wearable/patient running by default, would need to scale
  the simulator deployment or run multiple patient ids to look more realistic
- no authentication on the API at all right now, anyone who can reach the
  service can post fake vitals or read everyone's data
- threshold checks are pretty basic (just min/max), nothing that looks at
  trends over time

## Future enhancements

- swap the in-memory map for DynamoDB (or Timestream since this is really
  time-series data) so state survives restarts and multiple replicas of
  rpm-service actually share the same data instead of each having their own
  seperate copy in memory
- push alerts to SNS instead of just storing them, so you'd actually get a
  text/email in a real deployment instead of having to check the dashboard
- add basic auth or an API key on the /vitals endpoint before this touches
  anything close to real patient data
- hook up CloudWatch once this is actually running on EKS for proper
  monitoring instead of eyeballing the html dashboard
- add real unit tests, currently there are none which is something the ci
  pipeline should really be running
- historical charts instead of just "latest reading", right now old data for
  a patient just gets overwritten when a new reading comes in

## Notes

Built this for a course project, not meant for actual clinical use. A few
things (like storage and threshold checks) are intentionally kept simple since
the point was showing the containerization + k8s + ci/cd pipeline end to end,
not building a hospital-grade monitoring system. An error occured a couple
times during testing where I forgot to set RPM_SERVICE_URL for the simulator
and it just kept failing silently in a loop, worth double checking that env
var is set right if the dashboard never gets any data.
