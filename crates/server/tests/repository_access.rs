mod repository_access_support;

use repository_access_support::fixture;
use sourcelab_repositories::{CollaboratorRole, RepositoryRepository, RepositoryStorageId, RepositoryVisibility};
use sourcelab_domain::DomainError;
use sourcelab_server::services::RepositoryService;
use sourcelab_domain::{CollaboratorRole, DomainError, RepositoryStorageId, RepositoryVisibility};
use sourcelab_server::services::RepositoryService;

#[actix_web::test]
async fn repository_visibility_when_caller_has_owner_collaborator_or_org_access() {
    let fixture = fixture().await;
    let service = RepositoryService::new(&fixture.db);

    assert!(service.get(fixture.public_repo.id, None).await.is_ok());
    assert!(matches!(
        service.get(fixture.private_repo.id, None).await,
        Err(DomainError::NotFound(_))
    ));
    for user_id in [fixture.owner, fixture.reader, fixture.guest] {
        assert!(
            service
                .get(fixture.private_repo.id, Some(user_id))
                .await
                .is_ok()
        );
    }
    assert!(matches!(
        service
            .get(fixture.private_repo.id, Some(fixture.outsider))
            .await,
        Err(DomainError::NotFound(_))
    ));
    assert!(
        service
            .get_by_owner_and_slug("owner", "private", Some(fixture.reader))
            .await
            .is_ok()
    );
    assert!(matches!(
        service
            .get_by_owner_and_slug("owner", "private", Some(fixture.outsider))
            .await,
        Err(DomainError::NotFound(_))
    ));
}

#[actix_web::test]
async fn repository_list_when_caller_is_not_an_organisation_member() {
    let fixture = fixture().await;
    let service = RepositoryService::new(&fixture.db);

    for caller_id in [None, Some(fixture.outsider), Some(fixture.reader)] {
        let repositories = service
            .list_by_project(fixture.project_id, caller_id)
            .await
            .expect("repository list should load");
        assert_eq!(repositories, vec![fixture.public_repo.clone()]);
    }
    let member_repositories = service
        .list_by_project(fixture.project_id, Some(fixture.guest))
        .await
        .expect("member repository list should load");
    assert_eq!(member_repositories.len(), 2);
}

#[actix_web::test]
async fn repository_mutation_and_push_when_caller_has_required_access() {
    let fixture = fixture().await;
    let service = RepositoryService::new(&fixture.db);

    for user_id in [fixture.owner, fixture.writer, fixture.developer] {
        assert!(
            service
                .can_push(&fixture.private_repo, user_id)
                .await
                .unwrap()
        );
    }
    for user_id in [fixture.reader, fixture.guest, fixture.outsider] {
        assert!(
            !service
                .can_push(&fixture.private_repo, user_id)
                .await
                .unwrap()
        );
    }
    for user_id in [fixture.owner, fixture.administrator, fixture.maintainer] {
        assert!(
            service
                .can_admin(&fixture.private_repo, user_id)
                .await
                .unwrap()
        );
    }
    for user_id in [fixture.writer, fixture.developer, fixture.outsider] {
        assert!(
            !service
                .can_admin(&fixture.private_repo, user_id)
                .await
                .unwrap()
        );
    }

    let owner_updated = service
        .update(
            fixture.private_repo.id,
            "owner-updated",
            RepositoryVisibility::Private,
            fixture.owner,
        )
        .await
        .expect("owner should update");
    assert_eq!(owner_updated.slug, "owner-updated");
    assert!(matches!(
        service
            .update(
                fixture.private_repo.id,
                "denied",
                RepositoryVisibility::Private,
                fixture.writer,
            )
            .await,
        Err(DomainError::PermissionDenied(_))
    ));
    let updated = service
        .update(
            fixture.private_repo.id,
            "updated",
            RepositoryVisibility::Private,
            fixture.administrator,
        )
        .await
        .expect("admin collaborator should update");
    assert_eq!(updated.slug, "updated");

    let deletable = RepositoryRepository::new(fixture.db.connection())
        .create(
            fixture.project_id,
            RepositoryStorageId::new(),
            fixture.owner,
            "owner",
            "deletable",
            RepositoryVisibility::Private,
        )
        .await
        .expect("deletable repository should be created");
    RepositoryRepository::new(fixture.db.connection())
        .add_collaborator(deletable.id, fixture.administrator, CollaboratorRole::Admin)
        .await
        .expect("admin collaborator should be created");
    assert!(matches!(
        service.delete(deletable.id, fixture.writer).await,
        Err(DomainError::PermissionDenied(_))
    ));
    service
        .delete(deletable.id, fixture.administrator)
        .await
        .expect("admin collaborator should delete");
}

#[actix_web::test]
async fn repository_creation_when_maintainer_creates_repo_sets_caller_as_owner() {
    let fixture = fixture().await;
    let service = RepositoryService::new(&fixture.db);

    let created = service
        .create(
            fixture.project_id,
            "maintainer-owned",
            RepositoryVisibility::Private,
            fixture.maintainer,
        )
        .await
        .expect("maintainer should create repository");

    assert_eq!(created.owner_id, fixture.maintainer);
}
