resource "axiom_slo" "checkout_availability" {
  name             = "Checkout availability"
  description      = "Share of checkout requests that do not fail"
  target           = 99.9
  window_days      = 30
  interval_minutes = 5
  labels           = [axiom_label.production.id]

  sli = {
    queries = [{
      name  = "sli"
      query = "['checkout-logs'] | summarize good = countif(status < 500), total = count()"
    }]
  }

  alerts = [
    {
      type             = "burn_rate"
      burn_rate        = 10
      window_minutes   = 60
      interval_minutes = 5
      notifier_ids     = [axiom_notifier.pagerduty.id]
    },
    {
      type             = "slo_failing"
      interval_minutes = 15
    },
  ]
}

resource "axiom_slo" "checkout_latency" {
  name             = "Checkout latency"
  target           = 99
  interval_minutes = 5

  sli = {
    kind      = "time"
    condition = { operator = "<", threshold = 800 }
    queries = [{
      name  = "sli"
      query = "['checkout-logs'] | summarize p95 = percentile(duration_ms, 95)"
    }]
  }
}
