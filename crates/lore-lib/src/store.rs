use std::sync::Arc;

use lore_storage::ImmutableStore;
use lore_storage::MutableStore;
use lore_storage::local::immutable_store;
use lore_storage::local::mutable_store;
use tracing::info;

use crate::config::LoreLibConfig;

#[derive(Debug, thiserror::Error)]
pub enum StoreError {
    #[error("failed to create immutable store: {0}")]
    ImmutableStore(String),
    #[error("failed to create mutable store: {0}")]
    MutableStore(String),
}

pub struct LoreStores {
    pub immutable: Arc<dyn ImmutableStore>,
    pub mutable: Arc<dyn MutableStore>,
}

pub async fn initialize_stores(config: &LoreLibConfig) -> Result<LoreStores, StoreError> {
    let immutable_path = config.immutable_store_path();
    let mutable_path = config.mutable_store_path();

    tokio::fs::create_dir_all(&immutable_path)
        .await
        .map_err(|e| StoreError::ImmutableStore(e.to_string()))?;
    tokio::fs::create_dir_all(&mutable_path)
        .await
        .map_err(|e| StoreError::MutableStore(e.to_string()))?;

    info!(
        immutable_path = %immutable_path.display(),
        mutable_path = %mutable_path.display(),
        "initializing Lore stores"
    );

    let options = immutable_store::ImmutableStoreCreateOptions {
        max_capacity: None,
        eviction_delay: None,
        max_size: None,
        compaction_delay: None,
    };

    let immutable: Arc<dyn ImmutableStore> = immutable_store::create(
        Some(immutable_path.as_path()),
        options,
        true,
        immutable_store::ImmutableStoreSettings {
            allow_partial_fragment: false,
            protect_local_fragment: false,
            implicit_durable_stored: true,
            flush_background: true,
            flush_delay_seconds: 5,
            target_capacity_percentage: 90,
            target_size_percentage: 90,
            compaction_parallel_groups: 2,
            verify_write: false,
            atime: false,
            initial_fan_out_level: lore_storage::local::fan_out::FAN_OUT_LEVEL_MAX,
            fan_out_threshold: lore_storage::local::fan_out::FAN_OUT_THRESHOLD_DEFAULT,
        },
    )
    .await
    .map_err(|e| StoreError::ImmutableStore(e.to_string()))?;

    let mutable: Arc<dyn MutableStore> = mutable_store::create(
        Some(mutable_path.as_path()),
        lore_storage::MutableStoreSettings {
            flush_delay_seconds: 5,
            initial_fan_out_level: lore_storage::local::fan_out::FAN_OUT_LEVEL_MAX,
            fan_out_threshold: lore_storage::local::fan_out::FAN_OUT_THRESHOLD_DEFAULT,
        },
        immutable.clone(),
    )
    .await
    .map_err(|e| StoreError::MutableStore(e.to_string()))?;

    Ok(LoreStores { immutable, mutable })
}
