resource "axiom_correlation" "checkout" {
  name           = "Checkout"
  slug           = "checkout"
  logs_dataset   = "checkout-logs"
  traces_dataset = "checkout-traces"
}
