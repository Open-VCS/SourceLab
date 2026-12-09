#!/usr/bin/env bash
# Download publicly licensed, author-supplied Unreal packages for tests only.
# This never writes fixtures into the SourceLab repository.
set -euo pipefail
dest="${1:?absolute output directory required}"
[[ "$dest" = /* ]] || { echo 'Use an absolute fixture directory' >&2; exit 1; }
mkdir -p "$dest"
cd "$dest"
verify() { printf '%s  %s\n' "$1" "$2" | sha256sum -c -; }
curl --max-time 20 --max-filesize 524288 -fsSLo rust-uasset.crate \
  https://static.crates.io/crates/rust-uasset/rust-uasset-0.2.1.crate
verify 0c9c2eb72aa822fb933b47cc49d1b41f798a54e3cf54c3f37d04ec9d9b4f02b2 rust-uasset.crate
# The crate's MIT-0 LICENSE covers its distributed, author-supplied test assets.
for name in LICENSE tests/data/DT_MyTable1.uasset tests/data/DT_UE57.uasset; do
  tar -xOzf rust-uasset.crate "rust-uasset-0.2.1/$name" > "${name##*/}"
done
verify 9fd86bcc1eee350e15b301e0a8a6967a08c22fb3f8701a099c74b811625a91fa DT_MyTable1.uasset
verify 234d669694c7ee0e31b133237b83b88baa7f0230db3d4067fe5b331ac0ea8166 DT_UE57.uasset
# UE5.1 empty editor map, originally from the MIT-licensed MassSample project.
curl --max-time 20 --max-filesize 524288 -fsSLo NewMap_UE51.umap \
  https://raw.githubusercontent.com/Far-Beyond-Pulsar/UASSET/a7a61fd3f40daa250305cbef9a56d1decf60d9c9/assets/UE51/Maps/NewMap.umap
verify 9824c77d91a071a4006afc2c8ebc6a04310cb4041cebd2dd977441ccc1a725e0 NewMap_UE51.umap
curl --max-time 20 --max-filesize 32768 -fsSLo MassSample.LICENSE \
  https://raw.githubusercontent.com/Megafunk/MassSample/ca9825861f35ab4f8e152351de2adb893b51ca70/LICENSE
verify aad602cf78a86b839ceccdf5ce89b90904848baceb66c53ede10d05dc638896d MassSample.LICENSE
# An authored UE5.6 asset from the same MIT project, pinned by its LFS digest.
curl --max-time 20 --max-filesize 524288 -fsSLo MEC_Visualization.uasset \
  https://media.githubusercontent.com/media/Megafunk/MassSample/ca9825861f35ab4f8e152351de2adb893b51ca70/Plugins/MassCommunitySample/Content/MassSample/MassConfigs/MEC_Visualization.uasset
verify 4ef668ec575309585393e7a6187bed4edcb8912ae1f5894def83cf0b6e209787 MEC_Visualization.uasset
# Original editor assets shipped by the MIT RealtimeTerrain project, not its third-party content.
terrain_commit=c279f5f2500bdac6e5a9cdcf7c453a0869539010
curl --max-time 30 --max-filesize 524288 -fsSLo BP_GRTManager.uasset \
  "https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Blueprints/BP_GRTManager.uasset"
verify 9940309917e22b9d6ba912c02472712cbdfbefbfe94c7dd4c21433b16223ad4d BP_GRTManager.uasset
curl --max-time 30 --max-filesize 524288 -fsSLo NewWorld.umap \
  "https://raw.githubusercontent.com/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Maps/NewWorld.umap"
verify 966a80cb6991727f921dc8ef8e1d4e67946a896e026463772076e5d33346ff3c NewWorld.umap
curl --max-time 30 --max-filesize 32768 -fsSLo RealtimeTerrain.LICENSE \
  "https://raw.githubusercontent.com/manndevani/RealtimeTerrain/$terrain_commit/LICENSE"
verify dd58199db67330e58667620db6c8a5ddcedb633a4e91ff833b03c943f726b8cc RealtimeTerrain.LICENSE
