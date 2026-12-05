// Package loremigrate inspects and safely copies Rust-era SourceLab Lore data
// into the layout used by the Go backend.
//
// SourceLab's Rust implementation used two on-disk shapes:
//
//   - flat: <root>/<storage-uuid>/.lore, used by the CLI adapter;
//   - nested: <root>/repos/<storage-uuid>/.lore, used by the in-process
//     lore-lib adapter, which also keeps shared stores under
//     <root>/immutable and <root>/mutable.
//
// Both shapes contain an ordinary Lore repository in each storage directory.
// If a nested repository has no local immutable/mutable stores, its content
// lives only in the shared stores; copying that directory alone would lose
// data, so inspection marks it as not standalone and migration refuses it.
//
// The package never mutates its source. Migrate copies into a new, empty
// destination through a staging directory and verifies every copied file
// before renaming it into place. Application metadata is read, never written:
// the Go store package already preserves the seaql_migrations ledger,
// app_metadata, app_schema_version and repository ids.
package loremigrate
