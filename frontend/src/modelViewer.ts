import {
  Box3, DirectionalLight, DoubleSide, HemisphereLight, LoadingManager,
  Mesh, MeshStandardMaterial, PerspectiveCamera, PMREMGenerator, Scene,
  Texture, Vector3, WebGLRenderer,
  type Material, type Object3D, type WebGLRenderTarget,
} from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { RoomEnvironment } from 'three/addons/environments/RoomEnvironment.js';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { OBJLoader } from 'three/addons/loaders/OBJLoader.js';
import { STLLoader } from 'three/addons/loaders/STLLoader.js';

class PreviewError extends Error {
  name = 'PreviewError';
}

export async function parseModel(mime: string, data: ArrayBuffer): Promise<Object3D> {
  if (mime === 'model/obj') {
    // Geometry and vertex colors only. Never resolve an mtllib from the chat origin.
    return new OBJLoader().parse(new TextDecoder().decode(data));
  }
  if (mime === 'model/stl') {
    const view = new DataView(data);
    // STLLoader otherwise trusts a binary face count before allocating its arrays.
    if (data.byteLength < 84 || (84 + view.getUint32(80, true) * 50 !== data.byteLength &&
        !/^.{0,4}solid/s.test(new TextDecoder('latin1').decode(data.slice(0, 9))))) {
      throw new PreviewError('Invalid STL file.');
    }
    const geometry = new STLLoader().parse(data);
    const colored = geometry.hasAttribute('color');
    return new Mesh(geometry, new MeshStandardMaterial({
      color: colored ? 0xffffff : 0xbbc8da, vertexColors: colored, side: DoubleSide,
    }));
  }
  if (mime !== 'model/gltf-binary' && mime !== 'model/gltf+json') {
    throw new PreviewError('Unsupported model format.');
  }

  // Only allow embedded resources. The loader creates temporary blob URLs for
  // embedded GLB textures, but a model itself must never supply such a URL.
  const embeddedOnly = 'Export a GLB with embedded textures and buffers for an inline preview.';
  const manager = new LoadingManager().setURLModifier((url) => {
    if (!/^(data:|blob:)/i.test(url)) throw new PreviewError(embeddedOnly);
    return url;
  });
  const loader = new GLTFLoader(manager);
  loader.register(({ json }) => {
    for (const resource of [...(json.buffers ?? []), ...(json.images ?? [])]) {
      if (resource.uri !== undefined && !/^data:/i.test(resource.uri)) throw new PreviewError(embeddedOnly);
    }
    return { name: 'EmbeddedResources' };
  });
  return (await loader.parseAsync(data, '')).scene;
}

function materialsOf(mesh: Mesh): Material[] {
  return Array.isArray(mesh.material) ? mesh.material : [mesh.material];
}

function disposeModel(model: Object3D) {
  const materials = new Set<Material>();
  const textures = new Set<Texture>();
  model.traverse((child) => {
    const mesh = child as Mesh;
    if (!mesh.geometry) return;
    mesh.geometry.dispose();
    for (const material of materialsOf(mesh)) materials.add(material);
  });
  for (const material of materials) {
    for (const value of Object.values(material)) {
      if (value instanceof Texture) textures.add(value);
    }
    material.dispose();
  }
  for (const texture of textures) {
    if (texture.image instanceof ImageBitmap) texture.image.close();
    texture.dispose();
  }
}

// Fit a bounding sphere into the narrower field of view, including portrait cards.
export function fitDistance(aspect: number, verticalFov: number): number {
  const halfAngle = Math.atan(Math.tan(verticalFov * Math.PI / 360) * Math.min(1, aspect));
  return 1.08 / Math.sin(halfAngle);
}

export async function mountViewer(host: HTMLElement, url: string, mime: string, signal: AbortSignal) {
  const response = await fetch(url, { signal });
  if (!response.ok) throw new PreviewError('The saved model is unavailable.');
  const model = await parseModel(mime, await response.arrayBuffer());
  let renderer: WebGLRenderer | undefined;
  let controls: OrbitControls | undefined;
  let observer: ResizeObserver | undefined;
  let environment: WebGLRenderTarget | undefined;
  const dispose = () => {
    observer?.disconnect();
    controls?.dispose();
    disposeModel(model);
    environment?.dispose();
    renderer?.dispose();
    renderer?.forceContextLoss();
    renderer?.domElement.remove();
  };

  try {
    signal.throwIfAborted();
    const bounds = new Box3().setFromObject(model, true);
    const radius = bounds.getSize(new Vector3()).length() / 2;
    if (!Number.isFinite(radius) || radius <= 0) throw new PreviewError('The model has no visible geometry.');
    const scene = new Scene();
    const center = bounds.getCenter(new Vector3());
    model.position.sub(center);
    scene.add(model);
    const camera = new PerspectiveCamera(36, 1, radius / 1000, radius * 100);
    const canvas = document.createElement('canvas');
    if (!canvas.getContext('webgl2', { alpha: true, antialias: true })) {
      throw new PreviewError('3D preview requires WebGL 2.');
    }
    const view = renderer = new WebGLRenderer({ canvas, alpha: true, antialias: true });
    view.setPixelRatio(Math.min(window.devicePixelRatio, 2));
    host.append(canvas);

    const key = new DirectionalLight(0xfff4e1, 2.1);
    key.position.set(4, 7, 5);
    const rim = new DirectionalLight(0xb5d6ff, 2.5);
    rim.position.set(-4, 3, -5);
    scene.add(key, rim, new HemisphereLight(0xf0f6ff, 0x858594, 1.25));
    if (mime.startsWith('model/gltf')) {
      // Reflect a local studio in metallic materials without loading an HDR file.
      const room = new RoomEnvironment();
      const pmrem = new PMREMGenerator(view);
      try {
        environment = pmrem.fromScene(room);
        scene.environment = environment.texture;
        scene.environmentIntensity = 0.65;
      } finally {
        pmrem.dispose();
        room.dispose();
      }
    }

    const orbit = controls = new OrbitControls(camera, canvas);
    orbit.minDistance = radius * 0.1;
    orbit.maxDistance = radius * 40;
    // Unmodified wheel events should scroll the chat, even over a large model.
    canvas.addEventListener('wheel', (event) => {
      if (!event.ctrlKey) event.stopImmediatePropagation();
    }, { capture: true, passive: true });
    const draw = () => view.render(scene, camera);
    orbit.addEventListener('change', draw);
    const reset = () => {
      orbit.target.set(0, 0, 0);
      camera.position.set(1, 0.66, 1.65).setLength(radius * fitDistance(camera.aspect, camera.fov));
      orbit.update();
      draw();
    };
    const resize = () => {
      const { clientWidth: width, clientHeight: height } = host;
      if (!width || !height) return;
      const prior = fitDistance(camera.aspect, camera.fov);
      camera.aspect = width / height;
      camera.position.sub(orbit.target).multiplyScalar(fitDistance(camera.aspect, camera.fov) / prior).add(orbit.target);
      camera.updateProjectionMatrix();
      view.setSize(width, height, false);
      draw();
    };
    resize();
    reset();
    observer = new ResizeObserver(resize);
    observer.observe(host);
    signal.addEventListener('abort', dispose, { once: true });

    return {
      reset,
      zoomIn: () => orbit.dollyIn(0.8),
      zoomOut: () => orbit.dollyOut(0.8),
      rotate: (angle: number) => orbit.rotateLeft(angle),
      wireframe(enabled: boolean) {
        model.traverse((child) => {
          if (!(child instanceof Mesh)) return;
          for (const material of materialsOf(child)) {
            if ('wireframe' in material) material.wireframe = enabled;
          }
        });
        draw();
      },
    };
  } catch (error) {
    dispose();
    throw error;
  }
}
