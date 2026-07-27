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

    // Auth routes
    cfg.service(handlers::auth::register);
    cfg.service(handlers::auth::login);
    cfg.service(handlers::auth::list_lore_tokens);
    cfg.service(handlers::auth::create_lore_token);
    cfg.service(handlers::auth::revoke_lore_token);
    cfg.service(handlers::auth::current_user);
    cfg.service(handlers::auth::logout);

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
    cfg.service(handlers::project::list_user_projects);
    cfg.service(handlers::project::get_or_create_default_project);

    // Repository routes
    cfg.service(handlers::repository::list_repositories);
    cfg.service(handlers::repository::create_repository);
    cfg.service(handlers::repository::get_repository);
    cfg.service(handlers::repository::update_repository);
    cfg.service(handlers::repository::delete_repository);
    cfg.service(handlers::repository::get_repository_by_path);
    cfg.service(handlers::repository::list_user_repositories);

    // Internal repository routes
    cfg.service(handlers::repository::check_repo_permission);
    cfg.service(handlers::repository::check_repo_permission_by_lore_id);

    // Issue routes
    cfg.service(handlers::issue::list_issues);
    cfg.service(handlers::issue::create_issue);
    cfg.service(handlers::issue::get_issue);
    cfg.service(handlers::issue::update_issue);
    cfg.service(handlers::issue::close_issue);
    cfg.service(handlers::issue::delete_issue);
    cfg.service(handlers::issue::list_user_issues);

    // Comment routes
    cfg.service(handlers::comment::list_comments);
    cfg.service(handlers::comment::create_comment);
    cfg.service(handlers::comment::get_comment);
    cfg.service(handlers::comment::update_comment);
    cfg.service(handlers::comment::delete_comment);

    // Pull request routes
    cfg.service(handlers::pull_request::list_user_pull_requests);

    // Lore browsing routes
    cfg.service(handlers::lore::get_tree);
    cfg.service(handlers::lore::get_file);
    cfg.service(handlers::lore::get_history);
    cfg.service(handlers::lore::get_readme);
    cfg.service(handlers::lore::commit_files);

    // Collaborator routes
    cfg.service(handlers::collaborator::list_collaborators);
    cfg.service(handlers::collaborator::add_collaborator);
    cfg.service(handlers::collaborator::remove_collaborator);
}
