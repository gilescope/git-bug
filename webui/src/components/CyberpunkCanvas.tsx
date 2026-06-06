import * as React from 'react';
import { useEffect, useRef } from 'react';
import * as THREE from 'three';

const PHOSPHOR_DIM = 0x2d6a3d;

function buildGrid(size: number, divisions: number, color: number): THREE.LineSegments {
  const geo = new THREE.BufferGeometry();
  const verts: number[] = [];
  const step = (size * 2) / divisions;
  for (let i = 0; i <= divisions; i++) {
    const v = -size + i * step;
    verts.push(-size, 0, v, size, 0, v);
    verts.push(v, 0, -size, v, 0, size);
  }
  geo.setAttribute('position', new THREE.Float32BufferAttribute(verts, 3));
  const mat = new THREE.LineBasicMaterial({ color, transparent: true, opacity: 0.35 });
  return new THREE.LineSegments(geo, mat);
}

export default function CyberpunkCanvas() {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;

    const renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true });
    renderer.setPixelRatio(window.devicePixelRatio);
    renderer.setClearColor(0x030806, 1);

    const scene = new THREE.Scene();
    scene.fog = new THREE.FogExp2(0x030806, 0.045);

    const camera = new THREE.PerspectiveCamera(60, 1, 0.1, 200);
    camera.position.set(0, 3.5, 10);
    camera.lookAt(0, 0, 0);

    // Receding floor grid
    const floor = buildGrid(40, 40, PHOSPHOR_DIM);
    floor.position.y = -2.5;
    scene.add(floor);

    // Ceiling grid (mirrored)
    const ceiling = buildGrid(40, 40, PHOSPHOR_DIM);
    ceiling.position.y = 4;
    ceiling.rotation.x = Math.PI;
    scene.add(ceiling);

    let animId: number;
    let t = 0;

    const resize = () => {
      const w = canvas.clientWidth;
      const h = canvas.clientHeight;
      renderer.setSize(w, h, false);
      camera.aspect = w / h;
      camera.updateProjectionMatrix();
    };

    const ro = new ResizeObserver(resize);
    ro.observe(canvas);
    resize();

    const animate = () => {
      animId = requestAnimationFrame(animate);
      t += 0.008;

      // Slow Z-flythrough: grid drifts toward viewer
      floor.position.z = ((t * 2) % 2) - 1;
      ceiling.position.z = ((t * 2) % 2) - 1;

      // Camera breathes slightly
      camera.position.y = 3.5 + Math.sin(t * 0.2) * 0.2;

      renderer.render(scene, camera);
    };
    animate();

    return () => {
      cancelAnimationFrame(animId);
      ro.disconnect();
      renderer.dispose();
    };
  }, []);

  return (
    <canvas
      ref={canvasRef}
      style={{
        position: 'fixed',
        inset: 0,
        width: '100%',
        height: '100%',
        zIndex: -2,
        display: 'block',
      }}
    />
  );
}
