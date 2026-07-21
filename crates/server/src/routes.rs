//! Route configuration.

use actix_web::web;

use crate::handlers;

/// Configure all application routes.
pub fn configure(cfg: &mut web::ServiceConfig) {
    // Health and readiness endpoints
    cfg.service(handlers::health);
    cfg.service(handlers::ready);

    // API v1 routes
    cfg.service(handlers::diagnostics);
}
