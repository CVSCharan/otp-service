import React, { useEffect, useRef } from "react"
import * as THREE from "three"

interface ThreeSecurityOrbProps {
  className?: string
  accentHex?: number
}

/**
 * Lightweight, responsive Three.js WebGL visualizer rendering a rotating
 * cryptographic icosahedron core with orbiting OTP data-packet particles.
 */
export const ThreeSecurityOrb: React.FC<ThreeSecurityOrbProps> = ({
  className = "",
  accentHex = 0x34d399,
}) => {
  const containerRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false

    const scene = new THREE.Scene()
    const width = container.clientWidth || 400
    const height = container.clientHeight || 300

    const camera = new THREE.PerspectiveCamera(45, width / height, 0.1, 100)
    camera.position.z = 5.2

    const renderer = new THREE.WebGLRenderer({ alpha: true, antialias: true, powerPreference: "high-performance" })
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2))
    renderer.setSize(width, height)
    container.appendChild(renderer.domElement)

    // Outer wireframe icosahedron (cryptographic shield)
    const outerGeo = new THREE.IcosahedronGeometry(1.65, 1)
    const outerMat = new THREE.MeshBasicMaterial({
      color: 0xa78bfa,
      wireframe: true,
      transparent: true,
      opacity: 0.45,
    })
    const outerMesh = new THREE.Mesh(outerGeo, outerMat)
    scene.add(outerMesh)

    // Inner glowing core
    const coreGeo = new THREE.OctahedronGeometry(0.75, 0)
    const coreMat = new THREE.MeshBasicMaterial({
      color: accentHex,
      wireframe: true,
      transparent: true,
      opacity: 0.85,
    })
    const coreMesh = new THREE.Mesh(coreGeo, coreMat)
    scene.add(coreMesh)

    // Orbiting ring
    const ringGeo = new THREE.TorusGeometry(2.25, 0.012, 8, 96)
    const ringMat = new THREE.MeshBasicMaterial({
      color: 0xc4b5fd,
      transparent: true,
      opacity: 0.35,
    })
    const ringMesh = new THREE.Mesh(ringGeo, ringMat)
    ringMesh.rotation.x = Math.PI / 2.6
    scene.add(ringMesh)

    // Orbiting OTP packet particles
    const particleCount = 140
    const positions = new Float32Array(particleCount * 3)
    for (let i = 0; i < particleCount; i++) {
      const theta = Math.random() * Math.PI * 2
      const phi = Math.acos(2 * Math.random() - 1)
      const r = 2.0 + Math.random() * 0.9
      positions[i * 3] = r * Math.sin(phi) * Math.cos(theta)
      positions[i * 3 + 1] = r * Math.sin(phi) * Math.sin(theta)
      positions[i * 3 + 2] = r * Math.cos(phi)
    }
    const pGeo = new THREE.BufferGeometry()
    pGeo.setAttribute("position", new THREE.BufferAttribute(positions, 3))
    const pMat = new THREE.PointsMaterial({
      color: accentHex,
      size: 0.045,
      transparent: true,
      opacity: 0.8,
    })
    const particles = new THREE.Points(pGeo, pMat)
    scene.add(particles)

    // Subtle pointer parallax
    let targetX = 0
    let targetY = 0
    const onPointerMove = (e: PointerEvent) => {
      const rect = container.getBoundingClientRect()
      targetX = ((e.clientX - rect.left) / rect.width - 0.5) * 0.5
      targetY = ((e.clientY - rect.top) / rect.height - 0.5) * 0.5
    }
    container.addEventListener("pointermove", onPointerMove)

    const ro = new ResizeObserver(() => {
      if (!container) return
      const w = container.clientWidth
      const h = container.clientHeight
      if (w > 0 && h > 0) {
        camera.aspect = w / h
        camera.updateProjectionMatrix()
        renderer.setSize(w, h)
      }
    })
    ro.observe(container)

    let raf = 0
    const animate = () => {
      if (!reducedMotion) {
        outerMesh.rotation.y += 0.0035
        outerMesh.rotation.x += 0.0015
        coreMesh.rotation.y -= 0.007
        coreMesh.rotation.z += 0.004
        ringMesh.rotation.z += 0.002
        particles.rotation.y += 0.0018
      }
      camera.position.x += (targetX - camera.position.x) * 0.05
      camera.position.y += (-targetY - camera.position.y) * 0.05
      camera.lookAt(0, 0, 0)

      renderer.render(scene, camera)
      raf = requestAnimationFrame(animate)
    }
    animate()

    return () => {
      cancelAnimationFrame(raf)
      ro.disconnect()
      container.removeEventListener("pointermove", onPointerMove)
      outerGeo.dispose()
      outerMat.dispose()
      coreGeo.dispose()
      coreMat.dispose()
      ringGeo.dispose()
      ringMat.dispose()
      pGeo.dispose()
      pMat.dispose()
      renderer.dispose()
      if (renderer.domElement.parentNode === container) {
        container.removeChild(renderer.domElement)
      }
    }
  }, [accentHex])

  return <div ref={containerRef} className={`w-full h-full ${className}`} aria-hidden="true" />
}
