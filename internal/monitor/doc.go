// Package monitor talks to the platform on behalf of the CLI: it reads log
// history from Loki and attaches the platform's scraper (Alloy) to environment
// networks so service metrics get collected. Alerts come in a later step.
package monitor
