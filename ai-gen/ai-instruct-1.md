# ai-instruct-1

* Rewrite everything in go+chi like `~/imalive`
* Add the same VERSION file starting with 2.0.0
* Remove the ARM build, keep only x86 but same tags conventions (using the new semver version)
* Use the same discord notifyer than `~/goocommerce`
* Keep the same environment variables, the deployment of 2.0.0 must be transparent
* Like `~/goocommerce` add OTEL logs, traces and metrics and `/v1/metrics` prometheus roote
* Like `~/goocommerce` and `~/imalive` add Swagger/OAS page in root endpoint with payload's documentations
* Remove the gitlab.com mirror from documentation
* Add a tutorial in `~/cwcloud-website`
