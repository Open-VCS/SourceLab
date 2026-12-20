#!/usr/bin/env bash
# Download publicly licensed, author-supplied Unreal packages for tests only.
# This never writes fixtures into the SourceLab repository.
set -euo pipefail
dest="${1:?absolute output directory required}"
[[ "$dest" = /* ]] || { echo 'Use an absolute fixture directory' >&2; exit 1; }
mkdir -p "$dest"
cd "$dest"
verify() { printf '%s  %s\n' "$1" "$2" | sha256sum -c -; }
# Reuse only bytes that match the pinned digest. An interrupted download never
# replaces the cache, and concurrent test runs can read complete files.
fetch() {
  local file="$1" hash="$2" timeout="$3" limit="$4" url="$5" staging
  if [[ -f "$file" ]] && verify "$hash" "$file" >/dev/null 2>&1; then
    printf '%s: verified cached fixture\n' "$file"
    return
  fi
  staging="$(mktemp "./.download.XXXXXX")"
  if curl --retry 2 --retry-max-time 90 --max-time "$timeout" --max-filesize "$limit" \
    -fsSLo "$staging" "$url" && verify "$hash" "$staging"; then
    mv -f -- "$staging" "$file"
  else
    rm -f -- "$staging"
    printf 'Could not prepare pinned Unreal fixture %s\n' "$file" >&2
    return 1
  fi
}

fetch rust-uasset.crate 0c9c2eb72aa822fb933b47cc49d1b41f798a54e3cf54c3f37d04ec9d9b4f02b2 20 524288 \
  https://static.crates.io/crates/rust-uasset/rust-uasset-0.2.1.crate
# The crate's MIT-0 LICENSE covers its distributed, author-supplied test assets.
for name in LICENSE tests/data/DT_MyTable1.uasset tests/data/DT_UE57.uasset; do
  staging="$(mktemp "./.extract.XXXXXX")"
  if ! tar -xOzf rust-uasset.crate "rust-uasset-0.2.1/$name" > "$staging"; then
    rm -f -- "$staging"
    exit 1
  fi
  mv -f -- "$staging" "${name##*/}"
done
verify 9fd86bcc1eee350e15b301e0a8a6967a08c22fb3f8701a099c74b811625a91fa DT_MyTable1.uasset
verify 234d669694c7ee0e31b133237b83b88baa7f0230db3d4067fe5b331ac0ea8166 DT_UE57.uasset
# UE5.1 empty editor map, originally from the MIT-licensed MassSample project.
fetch NewMap_UE51.umap 9824c77d91a071a4006afc2c8ebc6a04310cb4041cebd2dd977441ccc1a725e0 20 524288 \
  https://raw.githubusercontent.com/Far-Beyond-Pulsar/UASSET/a7a61fd3f40daa250305cbef9a56d1decf60d9c9/assets/UE51/Maps/NewMap.umap
fetch MassSample.LICENSE aad602cf78a86b839ceccdf5ce89b90904848baceb66c53ede10d05dc638896d 20 32768 \
  https://raw.githubusercontent.com/Megafunk/MassSample/ca9825861f35ab4f8e152351de2adb893b51ca70/LICENSE
# An authored UE5.6 asset from the same MIT project, pinned by its LFS digest.
fetch MEC_Visualization.uasset 4ef668ec575309585393e7a6187bed4edcb8912ae1f5894def83cf0b6e209787 20 524288 \
  https://media.githubusercontent.com/media/Megafunk/MassSample/ca9825861f35ab4f8e152351de2adb893b51ca70/Plugins/MassCommunitySample/Content/MassSample/MassConfigs/MEC_Visualization.uasset
# Original editor assets shipped by the MIT RealtimeTerrain project, not its third-party content.
terrain_commit=c279f5f2500bdac6e5a9cdcf7c453a0869539010
fetch BP_GRTManager.uasset 9940309917e22b9d6ba912c02472712cbdfbefbfe94c7dd4c21433b16223ad4d 30 524288 \
  "https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Blueprints/BP_GRTManager.uasset"
fetch NewWorld.umap 966a80cb6991727f921dc8ef8e1d4e67946a896e026463772076e5d33346ff3c 30 524288 \
  "https://raw.githubusercontent.com/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Maps/NewWorld.umap"
fetch RealtimeTerrain.LICENSE dd58199db67330e58667620db6c8a5ddcedb633a4e91ff833b03c943f726b8cc 30 32768 \
  "https://raw.githubusercontent.com/manndevani/RealtimeTerrain/$terrain_commit/LICENSE"
# Original Blueprint with linked native K2 pins, saved in UE 5.8.2.
fetch BP_BrushBaker.uasset 0813bac6feb0baff4c5252cb5a8c5d45c837238bad0e3c5c9b9a0fc805469220 30 524288 \
  "https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Blueprints/BP_BrushBaker.uasset"
# Same original MassSample benchmark Blueprint at two commits. The earlier
# UE5.1 asset predates the benchmark fix and exercises GUID matching across
# real additions/removals and connection changes (some records decode partially).
benchmark=Plugins/MassCommunitySample/Content/MassSample/Experimental/Benchmark/BP_BenchMarkSwapper.uasset
fetch BP_BenchMarkSwapper_Before.uasset ad1f775299047c17bbc9804174a742f57f542d91caee65c8e262a8601e10d44d 30 524288 \
  "https://media.githubusercontent.com/media/Megafunk/MassSample/116142595d60d1a9bf4d80d1f9b91a1817c592b9/$benchmark"
fetch BP_BenchMarkSwapper.uasset f2348386cb17b213dd7ede6c7a74efec73a78f147b2bab2f7f84b9dd706413c4 30 524288 \
  "https://media.githubusercontent.com/media/Megafunk/MassSample/ca9825861f35ab4f8e152351de2adb893b51ca70/$benchmark"
# Authored material instances from the same pinned UE 5.8.2 terrain project.
materials="https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/$terrain_commit/Plugins/GRT/Content/Materials"
fetch MI_GRT_MWAM_DesertExample.uasset ef049e65d06ebbd233ff455aa8206bbedc611b894d9d266558dcbec8ebb2ef8b 30 524288 \
  "$materials/VHFM/MI_GRT_MWAM_DesertExample.uasset"
fetch MI_GRT_MWAM_IslandExample.uasset 26bec926f9272291a796c58a2c53fb4496ebd28595211628c506e25f3c3a454a 30 524288 \
  "$materials/VHFM/MI_GRT_MWAM_IslandExample.uasset"
fetch M_GRT_ImportedModel.uasset 4f27bed40fad4363235c4a0a181b9035367d24b1021fbf100f497b1869a81b6e 30 524288 \
  "$materials/Models/M_GRT_ImportedModel.uasset"
# Two pinned UE5.0.3 revisions from Concordia's MIT sonic boilerplate project.
sonic=https://raw.githubusercontent.com/concordia-dcart/UE5-sonic-boilerplate
hello=sonicBoilerplate/Content/01_HelloWorld/MetaSounds/Sources/HelloWorld.uasset
fetch MS_HelloWorld_Before.uasset 6f53b41c5c7d3390e625dfdad0b67a051b59ddf5f2bd0824be39dbb58f4a3272 30 524288 \
  "$sonic/4eaf6d927a08c647e560b38625ca183ea85fe229/$hello"
fetch MS_HelloWorld_After.uasset ac870787ea45e3855a03f9489d60c384e0f8a98d10704c8c9c4f4c080ef9f8d4 30 524288 \
  "$sonic/bcacec5be08c48b24dc9b675858c52b813ffac60/$hello"

fetch SonicBoilerplate.LICENSE 0e90c25cab03dd36c18074414df22a91a31eca71cc6c8f4d23863314758197d1 30 32768 \
  "$sonic/39ba734492056b5392dcf9728d53ac03269c5f26/LICENSE"
fetch BP_BrushBaker_Before.uasset f96774b3e07d17827e3c8fd9a518150b06cc00653f37fa800500c85155256bdb 30 524288 \
  https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/1b8a3d18a72ac3335f7186674d3b4e67e7f301cc/Plugins/GRT/Content/Blueprints/BP_BrushBaker.uasset
# Author-provided MIT UE5.8 MetaSound plugin example.
dsp=https://raw.githubusercontent.com/alexirae/unreal-audio-dsp-template-UE5/a920d847f1008b17f479accdd0a8abaaa25e422e
fetch MS_VolumeNode_UE58.uasset 6891833f248266babc4384b991afb939c6f1827d056fa087837ac5d2dd909291 30 524288 \
  "$dsp/Content/VolumeNode_MetaSound.uasset"
fetch AudioDSPTemplate.LICENSE 9b66acb24acfca7cb7680afdfc575a3b08b25cf69f5c7c252411c50899698060 30 32768 \
  "$dsp/LICENSE"
# Authored MIT Widget Blueprint event graph in the Concordia project.
fetch WB_RadialSlider.uasset 4d001aaa296ca6ff87e77e0c1bbf719c69dc40a738edfc0b1c960a915fbec48e 30 524288 \
  "$sonic/39ba734492056b5392dcf9728d53ac03269c5f26/sonicBoilerplate/Content/UI/Widgets/WB_RadialSlider.uasset"
# Authored UMG canvas and nested panels, from the same MIT fixture revision.
fetch TackPlayer_HUD.uasset 6eeedca950d9a780b4d5af86187bc4ef3edd403d1e49e33732e82da760a245aa 30 524288 \
  "$sonic/39ba734492056b5392dcf9728d53ac03269c5f26/sonicBoilerplate/Content/UI/TackPlayer_HUD.uasset"
# MIT KawaiiPhysics example for an actual UE5.8.4 pose graph, not a template asset.
kawaii=https://raw.githubusercontent.com/pafuhana1213/KawaiiPhysics/82fd57ec0efd761f38218260de58007f2690206b
fetch ABP_01_01_RootBone.uasset 916ad1d7ba422db9a2fb6e4028aa2339c5fb95b386f345a800283beb0e47edc2 30 524288 \
  "$kawaii/Content/KawaiiPhysicsSample/Examples/01_BoneChain/ABP_01_01_RootBone.uasset"
fetch KawaiiPhysics.LICENSE 9a06867eeb04a441eb68e6c0e1fb1189691a3cd708c2507d123d369884c1dfdb 30 32768 \
  "$kawaii/LICENSE"
# Original MIT brush Texture2D with a saved editor thumbnail, at two Unreal versions.
fetch_brush_texture() {
  local revision="$1" target="$2" hash="$3"
  fetch "$target" "$hash" 30 524288 \
    "https://media.githubusercontent.com/media/manndevani/RealtimeTerrain/$revision/Plugins/GRT/Content/Textures/T_Brush_Hard.uasset"
}
fetch_brush_texture 1b8a3d18a72ac3335f7186674d3b4e67e7f301cc TextureBrush_UE57.uasset \
  a47952963eca7e2eb02ee9e995793978a6f87fa5883019e61f3b1b6c75214149
fetch_brush_texture "$terrain_commit" TextureBrush_UE58.uasset \
  3404aaa884bf5b765b852b1ae7384f1cfb98cdcdd01ef2bc5addf0986d17ff8f
# Author-provided MIT gameplay-ability example authored in Unreal 5.6.1.
gasam=https://raw.githubusercontent.com/samuellapointe/GASam/d02ce239921eef328e10009c975ec6bf432b7e70
fetch GASam.LICENSE 0911b0d9ff16309e8d279a2d10d946119f30e7682d00a55738f30bb0658cb30e 30 32768 \
  "$gasam/LICENSE.txt"
fetch TextureFlame_UE56.uasset 4050dbc2027dd563b10269bbb8d4e03b221b6516e1a1af64f95a831ac9e8e9ee 30 524288 \
  "$gasam/Content/Assets/Textures/T_FlameMask.uasset"
# Authored actor Blueprint with a saved editor JPEG and an unrelated generated-class record.
fetch BlueprintFireball_UE56.uasset 9bff85bbb3ede8aaf7bc7b3b55df74f1b1cea31905d164b477fc496a7944f5a2 30 524288 \
  "$gasam/Content/Blueprints/Objects/BP_Fireball.uasset"
