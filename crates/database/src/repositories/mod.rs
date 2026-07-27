//! Repository adapters for domain entities.
//!
//! All repository operations are transactional. SeaORM types are kept internal.
//! Domain types are the only public interface.

pub mod issue_comment_repo;
pub mod issue_repo;
pub mod lore_token_repo;
pub mod membership_repo;
pub mod organisation_repo;
pub mod project_repo;
pub mod pull_request_repo;
pub mod repository_repo;
pub mod session_repo;
pub mod user_repo;

pub use issue_comment_repo::IssueCommentRepository;
pub use issue_repo::IssueRepository;
pub use lore_token_repo::LoreTokenRepository;
pub use membership_repo::MembershipRepository;
pub use organisation_repo::OrganisationRepository;
pub use project_repo::ProjectRepository;
pub use pull_request_repo::PullRequestRepository;
pub use repository_repo::RepositoryRepository;
pub use session_repo::SessionRepository;
pub use user_repo::UserRepository;
