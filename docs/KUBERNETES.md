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

## Container registry

`asdlc-init` assumes no vendor. It asks for the address, which is the host and path without the image name. CI then pushes `<address>/<repository name>:<commit>` after a merge to `main`, and prints the digest. The `enterprise-prod` tier scans the image first and pushes only that image. Pull requests never push. An empty address builds without pushing.

| Registry | Address | User name | Password |
|---|---|---|---|
| Any, such as Harbor or Quay | `registry.example.com/team` | Robot account | Its token |
| [Oracle OCI](https://docs.oracle.com/iaas/Content/Registry/Tasks/registrypushingimagesusingthedockercli.htm) | `ocir.REGION.oci.oraclecloud.com/NAMESPACE` | `NAMESPACE/user` | Auth token |
| [Google Artifact Registry](https://docs.cloud.google.com/artifact-registry/docs/docker/authentication) | `REGION-docker.pkg.dev/PROJECT/REPOSITORY` | `_json_key_base64` | Service account key in base64 |
| Amazon ECR | `ACCOUNT.dkr.ecr.REGION.amazonaws.com` | `AWS` | Valid for 12 hours, so log in from the pipeline instead |

The login never goes into the repository. Store it in the CI system:

| CI | Where |
|---|---|
| GitHub Actions | Repository secrets `REGISTRY_USERNAME` and `REGISTRY_PASSWORD` |
| GitLab CI | Protected and masked variables with the same names |
| Azure DevOps | Secret pipeline variables with the same names |
| Jenkins | A username and password credential with the id `container-registry` |
| Tekton | A secret `container-registry` with the keys `username` and `password` |

To use short-lived cloud logins, add your cloud's login step before the push and do not set the user name. In Jenkins, also remove the `withCredentials` block, and in Tekton the two `REGISTRY_` variables. `scripts/ci/push_image.sh` then uses the login that is already there. That step is specific to a vendor, so `asdlc-init` does not generate it.

## Jenkins

`Jenkinsfile` is for a multibranch pipeline. It runs in a container with the Docker Pipeline plugin. For the OpenShift platform it uses pods from the Kubernetes plugin instead, and builds the image with Buildah.

## Tekton

`.tekton/ci.yaml` runs with Pipelines as Code, which is part of OpenShift Pipelines. It checks each pull request to `main` and each merge.

Jenkins and Tekton work with several Git hosts, so their templates are in `docs/`, and `CODEOWNERS` is in the root.

## What was tested

- Rendered charts and Argo CD files against the published schemas, for every platform.
- On a Kubernetes 1.37 cluster: the chart and Argo CD 3.6 in namespaces with the `restricted` Pod Security level, the network policy, and the Tekton pipeline in a `baseline` namespace. The chart also ran with a user id from an OpenShift range, and the API server accepted the `Route`.
- Pushes to a private registry that asks for a login, with Docker, Buildah, Jenkins and Tekton.
- The Jenkins stages in Jenkins 2.346, without the Docker and Kubernetes plugins.

Not tested: a registry of a cloud vendor, the push step on GitHub, GitLab and Azure, a real OpenShift, GKE, EKS or AKS cluster, their load balancers and cloud identity, Jenkins with Docker or pod agents, and Pipelines as Code reacting to a real pull request.
