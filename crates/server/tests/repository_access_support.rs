use sourcelab_database::{Database, DatabaseConfig};
use sourcelab_organisations::{MembershipRepository, MembershipRole, OrganisationRepository};
use sourcelab_repositories::{CollaboratorRole, ProjectRepository, Repository, RepositoryRepository, RepositoryStorageId, RepositoryVisibility};
use sourcelab_users::UserRepository;
use sourcelab_domain::UserId;

pub struct Fixture {
    pub db: Database,
    pub project_id: sourcelab_domain::ProjectId,
    pub owner: UserId,
    pub guest: UserId,
    pub developer: UserId,
    pub maintainer: UserId,
    pub reader: UserId,
    pub writer: UserId,
    pub administrator: UserId,
    pub outsider: UserId,
    pub private_repo: Repository,
    pub public_repo: Repository,
}

pub async fn fixture() -> Fixture {
    let db = Database::new(DatabaseConfig {
        url: "sqlite::memory:".to_string(),
        max_connections: 1,
        min_connections: 1,
        ..DatabaseConfig::default()
    })
    .await
    .expect("in-memory database should connect");
    db.apply_sqlite_pragmas()
        .await
        .expect("SQLite pragmas should apply");
    sourcelab_migration::run_migrations(db.connection())
        .await
        .expect("migrations should apply");

    let conn = db.connection();
    let users = UserRepository::new(conn);
    let owner = users
        .create("owner", "owner@example.test", "hash")
        .await
        .expect("owner should be created");
    let guest = users
        .create("guest", "guest@example.test", "hash")
        .await
        .expect("guest should be created");
    let developer = users
        .create("developer", "developer@example.test", "hash")
        .await
        .expect("developer should be created");
    let maintainer = users
        .create("maintainer", "maintainer@example.test", "hash")
        .await
        .expect("maintainer should be created");
    let reader = users
        .create("reader", "reader@example.test", "hash")
        .await
        .expect("reader should be created");
    let writer = users
        .create("writer", "writer@example.test", "hash")
        .await
        .expect("writer should be created");
    let administrator = users
        .create("administrator", "administrator@example.test", "hash")
        .await
        .expect("administrator should be created");
    let outsider = users
        .create("outsider", "outsider@example.test", "hash")
        .await
        .expect("outsider should be created");

    let organisation = OrganisationRepository::new(conn)
        .create("access", "Access")
        .await
        .expect("organisation should be created");
    let memberships = MembershipRepository::new(conn);
    for (user_id, role) in [
        (owner.id, MembershipRole::Owner),
        (guest.id, MembershipRole::Guest),
        (developer.id, MembershipRole::Developer),
        (maintainer.id, MembershipRole::Maintainer),
    ] {
        memberships
            .create(organisation.id, user_id, role)
            .await
            .expect("membership should be created");
    }

    let project = ProjectRepository::new(conn)
        .create(organisation.id, "project", "Project")
        .await
        .expect("project should be created");
    let repositories = RepositoryRepository::new(conn);
    let private_repo = repositories
        .create(
            project.id,
            RepositoryStorageId::new(),
            owner.id,
            "owner",
            "private",
            RepositoryVisibility::Private,
        )
        .await
        .expect("private repository should be created");
    let public_repo = repositories
        .create(
            project.id,
            RepositoryStorageId::new(),
            owner.id,
            "owner",
            "public",
            RepositoryVisibility::Public,
        )
        .await
        .expect("public repository should be created");
    for (user_id, role) in [
        (reader.id, CollaboratorRole::Read),
        (writer.id, CollaboratorRole::Write),
        (administrator.id, CollaboratorRole::Admin),
    ] {
        repositories
            .add_collaborator(private_repo.id, user_id, role)
            .await
            .expect("collaborator should be created");
    }

    Fixture {
        db,
        project_id: project.id,
        owner: owner.id,
        guest: guest.id,
        developer: developer.id,
        maintainer: maintainer.id,
        reader: reader.id,
        writer: writer.id,
        administrator: administrator.id,
        outsider: outsider.id,
        private_repo,
        public_repo,
    }
}
