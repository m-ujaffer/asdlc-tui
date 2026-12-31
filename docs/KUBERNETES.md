# Kubernetes, delivery and enterprise CI

## One chart, one values file per platform

Every service gets the same Helm chart in `infra/helm`. The platform choice adds `values-<platform>.yaml`, which holds the only differences:

| Platform | What differs |
|---|---|
| Any Kubernetes | Nothing. `HTTPRoute` through the Gateway you name |
| OpenShift | No fixed user id, because the restricted SCCs assign one per project. `Route` with TLS. The same file serves ROSA and ARO |
| GKE | Load balancer health check (`HealthCheckPolicy`), and network access to the metadata server for Workload Identity |
| EKS | Pod targets and health check on the ALB (`TargetGroupConfiguration`), and network access to the Pod Identity agent |
| AKS | Service account annotation and pod label for Entra Workload ID |

`expose` and `cloudIdentity` are off until you turn them on in that file, so a new repository opens nothing to the outside and asks for no cloud access.

To move to another platform, add its values file. The templates stay the same. A plugin can add a platform, such as Rancher, with a layer on the `platform` axis.

The tool does not create clusters, gateways or IAM roles. Use an infrastructure module repository for those.

## Delivery

- **Helm**: your deployment pipeline runs `helm upgrade --install` with the platform's values file.
- **Argo CD**: the repository also holds an `AppProject`, and one `Application` each for dev, staging and prod, in `infra/argocd`. Argo CD still uses the Helm chart. Dev and staging follow `main`. Production waits for a person to sync it. `infra/argocd/promote.sh` writes an image digest into the settings of one environment, for a pull request.

The generated CI builds, scans and lists the contents of the image. It does not push it, because registries and their logins differ. Add that step for your registry.

## Jenkins

`Jenkinsfile` is for a multibranch pipeline. It runs in a container with the Docker Pipeline plugin. For the OpenShift platform it uses pods from the Kubernetes plugin instead, and builds the image with Buildah.

## Tekton

`.tekton/ci.yaml` runs with Pipelines as Code, which is part of OpenShift Pipelines. It checks each pull request to `main` and each merge.

Jenkins and Tekton work with several Git hosts, so their templates are in `docs/`, and `CODEOWNERS` is in the root.

## What was tested

- Rendered charts and Argo CD files against the published schemas, for every platform.
- On a Kubernetes 1.37 cluster: the chart and Argo CD 3.6 in namespaces with the `restricted` Pod Security level, the network policy, and the Tekton pipeline in a `baseline` namespace. The chart also ran with a user id from an OpenShift range, and the API server accepted the `Route`.
- The Jenkins stages in Jenkins 2.346, without the Docker and Kubernetes plugins.

Not tested: a real OpenShift, GKE, EKS or AKS cluster, their load balancers and cloud identity, Jenkins with Docker or pod agents, and Pipelines as Code reacting to a real pull request.
