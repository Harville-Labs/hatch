variable "REGISTRY" {
  default = "ghcr.io/harville-labs/hatch"
}

variable "TAGS" {
  default = "dev"
}

variable "VERSION" {
  default = "dev"
}

variable "PLATFORMS" {
  default = ""
}

variable "CACHE_SCOPE" {
  default = ""
}

variable "CACHE_WRITE" {
  default = true
}

variable "PUSH_BY_DIGEST" {
  default = false
}

group "default" {
  targets = ["image"]
}

target "image" {
  name       = img
  matrix     = { img = ["gateway", "api", "egress", "workspace", "desktop", "docker"] }
  context    = "."
  dockerfile = "images/${img}/Dockerfile"
  args       = { VERSION = VERSION }
  tags       = PUSH_BY_DIGEST ? [] : [for tag in split(",", TAGS) : "${REGISTRY}/${img}:${tag}"]
  output     = PUSH_BY_DIGEST ? ["type=image,name=${REGISTRY}/${img},push-by-digest=true,name-canonical=true,push=true"] : []
  platforms  = PLATFORMS == "" ? [] : split(",", PLATFORMS)
  cache-from = CACHE_SCOPE == "" ? [] : ["type=gha,scope=${img}-${CACHE_SCOPE}"]
  cache-to   = CACHE_SCOPE == "" || !CACHE_WRITE ? [] : ["type=gha,scope=${img}-${CACHE_SCOPE},mode=max"]
}
