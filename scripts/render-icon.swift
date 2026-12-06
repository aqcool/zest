import Cocoa
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

guard CommandLine.arguments.count >= 2 else {
    fputs("Usage: render-icon.swift <output.png>\n", stderr)
    exit(1)
}
let outputPath = CommandLine.arguments[1]
let outputURL = URL(fileURLWithPath: outputPath)
try FileManager.default.createDirectory(at: outputURL.deletingLastPathComponent(), withIntermediateDirectories: true)

let size = 1024
let colorSpace = CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB()
guard let ctx = CGContext(
    data: nil,
    width: size,
    height: size,
    bitsPerComponent: 8,
    bytesPerRow: 0,
    space: colorSpace,
    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
) else {
    fputs("Failed to create CGContext\n", stderr)
    exit(1)
}

ctx.setAllowsAntialiasing(true)
ctx.setShouldAntialias(true)
ctx.interpolationQuality = .high

func rgba(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat, _ a: CGFloat = 1.0) -> CGColor {
    CGColor(colorSpace: colorSpace, components: [r / 255.0, g / 255.0, b / 255.0, a])!
}

func makeSquirclePath(center: CGPoint, halfSize: CGFloat, exponent: CGFloat = 4.6, steps: Int = 360) -> CGPath {
    let path = CGMutablePath()
    let p = 2.0 / exponent
    for i in 0..<steps {
        let theta = (Double(i) / Double(steps)) * 2.0 * Double.pi
        let ct = cos(theta)
        let st = sin(theta)
        let x = center.x + halfSize * CGFloat(copysign(pow(abs(ct), Double(p)), ct))
        let y = center.y + halfSize * CGFloat(copysign(pow(abs(st), Double(p)), st))
        if i == 0 {
            path.move(to: CGPoint(x: x, y: y))
        } else {
            path.addLine(to: CGPoint(x: x, y: y))
        }
    }
    path.closeSubpath()
    return path
}

func makeGradient(_ colors: [CGColor], locations: [CGFloat]) -> CGGradient {
    CGGradient(colorsSpace: colorSpace, colors: colors as CFArray, locations: locations)!
}

func addViewfinderCorner(_ path: CGMutablePath, corner: CGPoint, armX: CGFloat, armY: CGFloat, radius: CGFloat) {
    let sx = armX >= 0 ? CGFloat(1) : CGFloat(-1)
    let sy = armY >= 0 ? CGFloat(1) : CGFloat(-1)
    let pStart = CGPoint(x: corner.x, y: corner.y + armY)
    let pBeforeCurve = CGPoint(x: corner.x, y: corner.y + sy * radius)
    let pAfterCurve = CGPoint(x: corner.x + sx * radius, y: corner.y)
    let pEnd = CGPoint(x: corner.x + armX, y: corner.y)
    path.move(to: pStart)
    path.addLine(to: pBeforeCurve)
    path.addQuadCurve(to: pAfterCurve, control: corner)
    path.addLine(to: pEnd)
}

let center = CGPoint(x: 512, y: 512)
let squircle = makeSquirclePath(center: center, halfSize: 412, exponent: 4.6)

// 1. Apple Dock 柔和外投影
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -14), blur: 26, color: rgba(6, 16, 40, 0.34))
ctx.addPath(squircle)
ctx.setFillColor(rgba(15, 34, 82, 1.0))
ctx.fillPath()
ctx.restoreGState()

// 2. 裁切到超椭圆内部，绘制海洋液态玻璃底色 + 柑橘琥珀光晕
ctx.saveGState()
ctx.addPath(squircle)
ctx.clip()

let bgGradient = makeGradient(
    [rgba(56, 189, 248), rgba(29, 100, 232), rgba(18, 52, 148), rgba(11, 24, 62)],
    locations: [0.0, 0.38, 0.72, 1.0]
)
ctx.drawLinearGradient(
    bgGradient,
    start: CGPoint(x: 340, y: 924),
    end: CGPoint(x: 700, y: 100),
    options: [.drawsBeforeStartLocation, .drawsAfterEndLocation]
)

// 顶部亮天青氛围光晕
let topGlow = makeGradient([rgba(125, 211, 252, 0.40), rgba(56, 189, 248, 0.0)], locations: [0.0, 1.0])
ctx.drawRadialGradient(
    topGlow,
    startCenter: CGPoint(x: 512, y: 830), startRadius: 0,
    endCenter: CGPoint(x: 512, y: 740), endRadius: 520,
    options: [.drawsBeforeStartLocation]
)

// 左下角微弱柑橘琥珀光晕（呼应 Zest 灵感）
let amberGlow = makeGradient([rgba(251, 191, 36, 0.30), rgba(245, 158, 11, 0.08), rgba(245, 158, 11, 0.0)], locations: [0.0, 0.45, 1.0])
ctx.drawRadialGradient(
    amberGlow,
    startCenter: CGPoint(x: 310, y: 270), startRadius: 0,
    endCenter: CGPoint(x: 340, y: 290), endRadius: 390,
    options: [.drawsBeforeStartLocation]
)

// 中心背后柔和折射背光
let centerGlow = makeGradient([rgba(255, 255, 255, 0.24), rgba(147, 197, 253, 0.0)], locations: [0.0, 1.0])
ctx.drawRadialGradient(
    centerGlow,
    startCenter: CGPoint(x: 512, y: 520), startRadius: 0,
    endCenter: CGPoint(x: 512, y: 520), endRadius: 310,
    options: [.drawsBeforeStartLocation]
)

// 3. 克制的四角取景框角标（象征截屏与贴图）
ctx.saveGState()
let frameMin: CGFloat = 228
let frameMax: CGFloat = 796
let arm: CGFloat = 68
let cornerR: CGFloat = 26
let cornerPath = CGMutablePath()
addViewfinderCorner(cornerPath, corner: CGPoint(x: frameMin, y: frameMax), armX: arm, armY: -arm, radius: cornerR)
addViewfinderCorner(cornerPath, corner: CGPoint(x: frameMax, y: frameMax), armX: -arm, armY: -arm, radius: cornerR)
addViewfinderCorner(cornerPath, corner: CGPoint(x: frameMax, y: frameMin), armX: -arm, armY: arm, radius: cornerR)
addViewfinderCorner(cornerPath, corner: CGPoint(x: frameMin, y: frameMin), armX: arm, armY: arm, radius: cornerR)

ctx.addPath(cornerPath)
ctx.setStrokeColor(rgba(255, 255, 255, 0.44))
ctx.setLineWidth(16)
ctx.setLineCap(.round)
ctx.setLineJoin(.round)
ctx.strokePath()
ctx.restoreGState()

// 4. 立体液态玻璃几何 Z 主体（纯平滑并集外轮廓，无折角交叉内线）
let zStroke = CGMutablePath()
zStroke.move(to: CGPoint(x: 362, y: 668))
zStroke.addLine(to: CGPoint(x: 662, y: 668))
zStroke.addLine(to: CGPoint(x: 362, y: 356))
zStroke.addLine(to: CGPoint(x: 662, y: 356))

// 底层阴影与轻微液态玻璃高光外缘
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -18), blur: 34, color: rgba(4, 12, 36, 0.48))
ctx.addPath(zStroke)
ctx.setStrokeColor(rgba(255, 255, 255, 0.55))
ctx.setLineWidth(78)
ctx.setLineCap(.round)
ctx.setLineJoin(.round)
ctx.strokePath()
ctx.restoreGState()

// 主体填充：利用 nonzero winding clip 消除交叉接缝
let zSilhouette = zStroke.copy(strokingWithWidth: 72, lineCap: .round, lineJoin: .round, miterLimit: 4)
ctx.saveGState()
ctx.addPath(zSilhouette)
ctx.clip(using: .winding)

let zGlassGrad = makeGradient(
    [rgba(255, 255, 255, 0.99), rgba(235, 246, 255, 0.95), rgba(196, 226, 255, 0.92)],
    locations: [0.0, 0.55, 1.0]
)
ctx.drawLinearGradient(
    zGlassGrad,
    start: CGPoint(x: 512, y: 710),
    end: CGPoint(x: 512, y: 314),
    options: [.drawsBeforeStartLocation, .drawsAfterEndLocation]
)

// 斜杠下方细腻柑橘折光高光（呼应 Zest 温暖点缀）
let citrusShimmer = makeGradient(
    [rgba(253, 224, 71, 0.24), rgba(251, 146, 60, 0.0)],
    locations: [0.0, 1.0]
)
ctx.drawRadialGradient(
    citrusShimmer,
    startCenter: CGPoint(x: 420, y: 400), startRadius: 0,
    endCenter: CGPoint(x: 440, y: 420), endRadius: 240,
    options: [.drawsBeforeStartLocation]
)
ctx.restoreGState()

// 5. 顶部液态玻璃椭圆光泽面 + 细腻内高光边缘
ctx.saveGState()
let glossRect = CGRect(x: 150, y: 690, width: 724, height: 340)
let glossPath = CGPath(ellipseIn: glossRect, transform: nil)
ctx.addPath(glossPath)
ctx.clip()
let glossGrad = makeGradient([rgba(255, 255, 255, 0.22), rgba(255, 255, 255, 0.0)], locations: [0.0, 1.0])
ctx.drawLinearGradient(glossGrad, start: CGPoint(x: 512, y: 924), end: CGPoint(x: 512, y: 690), options: [.drawsBeforeStartLocation])
ctx.restoreGState()

// 超椭圆内边缘液态反光环
let rimPath = makeSquirclePath(center: center, halfSize: 410.5, exponent: 4.6)
ctx.addPath(rimPath)
ctx.setStrokeColor(rgba(255, 255, 255, 0.42))
ctx.setLineWidth(3)
ctx.strokePath()

ctx.restoreGState() // end squircle clip

guard let cgImage = ctx.makeImage(),
      let dest = CGImageDestinationCreateWithURL(outputURL as CFURL, UTType.png.identifier as CFString, 1, nil) else {
    fputs("Failed to encode PNG\n", stderr)
    exit(1)
}
CGImageDestinationAddImage(dest, cgImage, nil)
if !CGImageDestinationFinalize(dest) {
    fputs("Failed to write PNG destination\n", stderr)
    exit(1)
}

print("Rendered icon: \(outputPath) (\(cgImage.width)x\(cgImage.height))")
