package handlers

import "net/http"

// RegisterRoutes mounts all 25 Stock Sentinel HTTP routes on mux.
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	// Auth
	mux.HandleFunc("GET /register", s.RegisterPage)
	mux.HandleFunc("POST /register", s.RegisterPost)
	mux.HandleFunc("GET /login", s.LoginPage)
	mux.HandleFunc("POST /login", s.LoginPost)
	mux.HandleFunc("GET /logout", s.Logout)

	// Dashboard & Pages
	mux.HandleFunc("GET /{$}", s.Index)
	mux.HandleFunc("GET /dashboard", s.Dashboard)
	mux.HandleFunc("GET /settings", s.SettingsPage)
	mux.HandleFunc("GET /support", s.SupportPage)
	mux.HandleFunc("POST /support/contact", s.SupportContact)

	// Portfolios
	mux.HandleFunc("POST /portfolio/create", s.CreatePortfolio)
	mux.HandleFunc("GET /portfolio/{id}", s.ViewPortfolio)
	mux.HandleFunc("GET /portfolio/{id}/edit", s.EditPortfolio)
	mux.HandleFunc("POST /portfolio/{id}/edit", s.EditPortfolio)
	mux.HandleFunc("POST /portfolio/{id}/delete", s.DeletePortfolio)
	mux.HandleFunc("POST /portfolio/{id}/refresh-prices", s.RefreshPortfolioPrices)
	mux.HandleFunc("GET /portfolio/{id}/live-prices", s.GetPortfolioLivePrices)
	mux.HandleFunc("POST /portfolio/{id}/analyze-ai", s.AnalyzePortfolioAI)

	// Holdings
	mux.HandleFunc("POST /portfolio/{id}/holding/create", s.CreateHolding)
	mux.HandleFunc("GET /holding/{id}/edit", s.EditHolding)
	mux.HandleFunc("POST /holding/{id}/edit", s.EditHolding)
	mux.HandleFunc("POST /holding/{id}/delete", s.DeleteHolding)

	// Alerts & Analytics
	mux.HandleFunc("GET /alerts", s.AlertsPage)
	mux.HandleFunc("POST /alert/{id}/dismiss", s.DismissAlert)
	mux.HandleFunc("POST /alerts/scan-ai", s.ScanAlertsAI)
	mux.HandleFunc("GET /analytics", s.AnalyticsPage)

	// Cron API
	mux.HandleFunc("POST /api/run-workflow", s.RunWorkflowAPI)
}
