# Import by date (YYYY-MM-DD). Do this when Hevy already has an entry for the
# date; creating one for an existing date fails with a 409.
terraform import hevy_body_measurement.weigh_in 2026-01-31
