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

group "default" {
  targets = ["image"]
}

target "image" {
  name       = img
  matrix     = { img = ["gateway", "api", "workspace", "desktop", "docker"] }
  context    = "."
  dockerfile = "images/${img}/Dockerfile"
  args       = { VERSION = VERSION }
  tags       = [for tag in split(",", TAGS) : "${REGISTRY}/${img}:${tag}"]
  platforms  = PLATFORMS == "" ? [] : split(",", PLATFORMS)
  cache-from = CACHE_SCOPE == "" ? [] : ["type=gha,scope=${img}-${CACHE_SCOPE}"]
  cache-to   = CACHE_SCOPE == "" ? [] : ["type=gha,scope=${img}-${CACHE_SCOPE},mode=max"]
}
