variable "title" {
  description = "Routine title as it shows in the Hevy app."
  type        = string
}

variable "notes" {
  description = "Routine notes."
  type        = string
  default     = null
}

variable "folder_id" {
  description = "ID of the routine folder to create the routine in. Hevy can't move a routine later, so changing this replaces it."
  type        = string
  default     = null
}

variable "intensity" {
  description = "Multiplier applied to every set's weight_kg (1.0 = as written, 0.6 = a deload week). The result is rounded to round_increment."
  type        = number
  default     = 1

  validation {
    condition     = var.intensity > 0 && var.intensity <= 2
    error_message = "intensity must be greater than 0 and at most 2."
  }
}

variable "round_increment" {
  description = "Weights are rounded to a multiple of this many kg after scaling (2.5 = the smallest plate pair most gyms have)."
  type        = number
  default     = 2.5

  validation {
    condition     = var.round_increment > 0
    error_message = "round_increment must be greater than 0."
  }
}

variable "rest_day" {
  description = "When true nothing is created (the routine has count = 0) and exercises may be empty."
  type        = bool
  default     = false
}

variable "exercises" {
  description = <<-EOT
    The exercises in order. `title` is looked up in Hevy's exercise library (or
    your custom exercises) and must match exactly, ignoring case. Each set
    group is written `repeat` times (default 1). `weight_kg` is the 100% weight
    and is scaled by `intensity`; leave it out for bodyweight and timed sets.
    A set has `reps` or a `rep_range`, not both.
  EOT
  type = list(object({
    title        = string
    rest_seconds = optional(number)
    notes        = optional(string)
    superset_id  = optional(number)
    sets = list(object({
      type             = optional(string, "normal")
      repeat           = optional(number, 1)
      weight_kg        = optional(number)
      reps             = optional(number)
      rep_range        = optional(object({ start = number, end = number }))
      distance_meters  = optional(number)
      duration_seconds = optional(number)
      custom_metric    = optional(number)
    }))
  }))
  default = []

  validation {
    condition     = var.rest_day || length(var.exercises) > 0
    error_message = "A routine that isn't a rest day needs at least one exercise."
  }

  validation {
    condition     = alltrue([for e in var.exercises : length(e.sets) > 0])
    error_message = "Every exercise needs at least one set."
  }
}
