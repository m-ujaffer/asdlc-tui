variable "name" {
  description = "Name of the namespace"
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$", var.name))
    error_message = "Use at most 63 lowercase letters, digits and hyphens."
  }
}

variable "labels" {
  description = "Labels of the namespace"
  type        = map(string)
  default     = {}
}

variable "cpu_limit" {
  description = "CPU that all pods may request"
  type        = string
}

variable "memory_limit" {
  description = "Memory that all pods may use"
  type        = string
}
