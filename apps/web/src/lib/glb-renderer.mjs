import { Box3, Group, LoadingManager, MeshNormalMaterial, PerspectiveCamera, Scene, Vector3, WebGLRenderer } from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { OBJLoader } from 'three/addons/loaders/OBJLoader.js';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { admitGLB } from './glb-admission.mjs';
import { isViewpoint } from './glb-viewpoint.mjs';
import { inlineGLTFContainer } from './gltf-inline-container.mjs';
import { admitOBJ, checkOBJScene } from './obj-admission.mjs';

const canvas = document.querySelector('canvas');
const controlsBar = document.querySelector('nav');
let dispose = () => {};
globalThis.addEventListener('pagehide', () => dispose(), { once: true });

async function openModel(buffer, port, compare, inline, obj) {
  let geometry;
  let renderer;
  let orbit;
  let resize;
  let material;
  let frame = 0;
  let alive = true;
  dispose = () => {
    alive = false;
    cancelAnimationFrame(frame);
    resize?.disconnect();
    orbit?.dispose();
    const geometries = new Set();
    geometry?.traverse((object) => { if (object.isMesh) geometries.add(object.geometry); });
    for (const geometry of geometries) geometry.dispose();
    material?.dispose();
    renderer?.dispose();
    renderer?.forceContextLoss();
    port.close();
  };
  try {
    const manager = new LoadingManager();
    manager.setURLModifier(() => { throw new Error('Model resource URLs are disabled.'); });
    let stats;
    if (obj) {
      const admitted = admitOBJ(buffer);
      // parse() consumes only the inline text; no MTLLoader, load(), or
      // material creator is involved. The admission policy rejects materials.
      geometry = new OBJLoader(manager).parse(admitted.text);
      stats = checkOBJScene(geometry, admitted);
    } else {
      const admitted = inline ? inlineGLTFContainer(buffer) : buffer;
      stats = admitGLB(admitted);
      geometry = (await new GLTFLoader(manager).parseAsync(admitted, '')).scene;
    }
    if (!alive) return;
    const box = new Box3().setFromObject(geometry, true);
    const center = box.getCenter(new Vector3());
    const size = box.getSize(new Vector3());
    const span = Math.max(size.x, size.y, size.z);
    if (!Number.isFinite(span) || span < 1e-8 || span > 1e8 || center.toArray().some((x) => !Number.isFinite(x) || Math.abs(x) > 1e8)) throw new Error('Unsupported model bounds.');
    material = new MeshNormalMaterial();
    const removed = new Set();
    geometry.traverse((object) => {
      if (!object.isMesh) return;
      for (const previous of Array.isArray(object.material) ? object.material : [object.material]) removed.add(previous);
      object.geometry.computeBoundingBox();
      object.geometry.computeBoundingSphere();
      if (!object.geometry.hasAttribute('normal')) object.geometry.computeVertexNormals();
      object.material = material;
    });
    for (const old of removed) old.dispose();
    const model = new Group();
    model.add(geometry);
    model.position.copy(center).multiplyScalar(-1 / span);
    model.scale.setScalar(1 / span);
    const scene = new Scene();
    scene.add(model);
    try {
      renderer = new WebGLRenderer({ canvas, alpha: true, antialias: false });
    } catch {
      port.postMessage({ kind: 'graphics-unavailable' });
      dispose();
      return;
    }
    const camera = new PerspectiveCamera(45, 1, 0.01, 30);
    camera.position.set(1.4, 1, 2.3);
    orbit = new OrbitControls(camera, canvas);
    orbit.enablePan = false;
    orbit.minDistance = 1.1;
    orbit.maxDistance = 7;
    orbit.update();
    orbit.saveState();
    let lastCamera = '';
    const paint = () => {
      if (!alive || frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        const width = Math.max(1, canvas.clientWidth);
        const height = Math.max(1, canvas.clientHeight);
        const ratio = Math.min(devicePixelRatio || 1, 1.5, Math.sqrt(1000000 / (width * height)));
        renderer.setPixelRatio(ratio);
        renderer.setSize(width, height, false);
        camera.aspect = width / height;
        camera.updateProjectionMatrix();
        renderer.render(scene, camera);
        canvas.dataset.triangles = String(renderer.info.render.triangles);
        const position = camera.position.toArray();
        const currentCamera = position.map((coordinate) => coordinate.toFixed(5)).join(',');
        canvas.dataset.camera = currentCamera;
        if (compare && currentCamera !== lastCamera && isViewpoint(position)) {
          lastCamera = currentCamera;
          port.postMessage({ kind: 'camera-position', position });
        }
      });
    };
    const action = (key) => {
      switch (key) {
        case 'ArrowLeft': orbit.rotateLeft(Math.PI / 12); break;
        case 'ArrowRight': orbit.rotateLeft(-Math.PI / 12); break;
        case 'ArrowUp': orbit.rotateUp(Math.PI / 12); break;
        case 'ArrowDown': orbit.rotateUp(-Math.PI / 12); break;
        case '+': case '=': orbit.dollyIn(1 / 1.15); break;
        case '-': orbit.dollyOut(1 / 1.15); break;
        case 'Home': orbit.reset(); break;
        default: return false;
      }
      orbit.update();
      paint();
      return true;
    };
    canvas.addEventListener('keydown', (event) => { if (action(event.key)) event.preventDefault(); });
    controlsBar.addEventListener('click', (event) => {
      const target = event.target;
      if (target instanceof HTMLButtonElement) action(target.value);
    });
    controlsBar.hidden = false;
    canvas.addEventListener('webglcontextlost', (event) => {
      event.preventDefault();
      if (alive) {
        port.postMessage({ kind: 'graphics-unavailable' });
        dispose();
      }
    }, { once: true });
    if (compare) {
      port.onmessage = (event) => {
        const command = event.data;
        if (!alive || command?.kind !== 'set-camera-position' || !isViewpoint(command.position)) return;
        camera.position.set(...command.position);
        orbit.update();
        paint();
      };
    }
    orbit.addEventListener('change', paint);
    resize = new ResizeObserver(paint);
    resize.observe(canvas);
    paint();
    port.postMessage({ kind: 'ready', ...stats, bounds: size.toArray(), position: camera.position.toArray() });
  } catch {
    port.postMessage({ kind: 'unsupported' });
    dispose();
  }
}

function receive(event) {
  if (event.source !== parent || parent === globalThis || event.ports.length !== 1) return;
  const compare = event.data?.kind === 'open-comparison';
  const inline = event.data?.kind === 'open-inline-gltf';
  const obj = event.data?.kind === 'open-obj';
  const buffer = compare || inline || obj ? event.data.buffer : event.data;
  if (!(buffer instanceof ArrayBuffer)) return;
  globalThis.removeEventListener('message', receive);
  void openModel(buffer, event.ports[0], compare, inline, obj);
}
globalThis.addEventListener('message', receive);
if (parent !== globalThis) parent.postMessage('versionlab-glb-frame-ready', '*');
