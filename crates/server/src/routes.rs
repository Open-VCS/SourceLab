//! Route configuration.

use actix_web::web;

use crate::handlers;

/// Configure all application routes.
pub fn configure(cfg: &mut web::ServiceConfig) {
    // Health and readiness endpoints
    cfg.service(handlers::health::health);
    cfg.service(handlers::health::ready);

    // API v1 system routes
    cfg.service(handlers::health::diagnostics);

    // Organisation routes
    cfg.service(handlers::organisation::list_organisations);
    cfg.service(handlers::organisation::create_organisation);
    cfg.service(handlers::organisation::get_organisation);
    cfg.service(handlers::organisation::update_organisation);
    cfg.service(handlers::organisation::delete_organisation);

    // Membership routes (nested under organisations)
    cfg.service(handlers::membership::list_memberships);
    cfg.service(handlers::membership::add_membership);
    cfg.service(handlers::membership::update_membership_role);
    cfg.service(handlers::membership::remove_membership);

    // Project routes (nested under organisations)
    cfg.service(handlers::project::list_projects);
    cfg.service(handlers::project::create_project);
    cfg.service(handlers::project::get_project);
    cfg.service(handlers::project::update_project);
    cfg.service(handlers::project::delete_project);
}
