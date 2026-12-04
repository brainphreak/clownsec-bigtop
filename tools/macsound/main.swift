// bigtop-sound: what a Mac is playing, for Big Top's mirroring -- ScreenCaptureKit's system audio
// (macOS 13+, the Screen & System Audio Recording permission; no extra driver), written to stdout
// as s16le stereo at 48 kHz until stdout closes. Big Top's own sound is left out.
import Foundation
import ScreenCaptureKit
import CoreMedia

let rate = 48000
let out = FileHandle.standardOutput
signal(SIGPIPE, SIG_IGN)

final class Sink: NSObject, SCStreamOutput, SCStreamDelegate {
    func stream(_ stream: SCStream, didOutputSampleBuffer sb: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .audio, sb.isValid, let fmt = sb.formatDescription,
              let asbd = CMAudioFormatDescriptionGetStreamBasicDescription(fmt)?.pointee else { return }
        let frames = CMSampleBufferGetNumSamples(sb)
        if frames == 0 { return }
        let ch = Int(asbd.mChannelsPerFrame)
        let isFloat = asbd.mFormatFlags & kAudioFormatFlagIsFloat != 0
        let planar = asbd.mFormatFlags & kAudioFormatFlagIsNonInterleaved != 0
        var block: CMBlockBuffer?
        let size = MemoryLayout<AudioBufferList>.size + MemoryLayout<AudioBuffer>.size * max(0, ch - 1)
        let raw = UnsafeMutableRawPointer.allocate(byteCount: size, alignment: 16)
        defer { raw.deallocate() }
        let list = raw.bindMemory(to: AudioBufferList.self, capacity: 1)
        guard CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(sb, bufferListSizeNeededOut: nil,
            bufferListOut: list, bufferListSize: size, blockBufferAllocator: nil, blockBufferMemoryAllocator: nil,
            flags: 0, blockBufferOut: &block) == noErr else { return }
        let bufs = UnsafeMutableAudioBufferListPointer(list)
        var pcm = Data(count: frames * 4)
        pcm.withUnsafeMutableBytes { (o: UnsafeMutableRawBufferPointer) in
            let d = o.bindMemory(to: Int16.self)
            func sample(_ c: Int, _ i: Int) -> Float {
                let c = min(c, ch - 1)
                if isFloat {
                    if planar, c < bufs.count, let p = bufs[c].mData?.assumingMemoryBound(to: Float.self) { return p[i] }
                    if let p = bufs[0].mData?.assumingMemoryBound(to: Float.self) { return p[i * ch + c] }
                } else {
                    if planar, c < bufs.count, let p = bufs[c].mData?.assumingMemoryBound(to: Int16.self) { return Float(p[i]) / 32768 }
                    if let p = bufs[0].mData?.assumingMemoryBound(to: Int16.self) { return Float(p[i * ch + c]) / 32768 }
                }
                return 0
            }
            for i in 0..<frames {
                for c in 0..<2 {
                    let v = max(-1, min(1, sample(c, i)))
                    d[i * 2 + c] = Int16(v * 32767)
                }
            }
        }
        do { try out.write(contentsOf: pcm) } catch { exit(0) } // Big Top stopped reading
    }
    func stream(_ stream: SCStream, didStopWithError error: Error) {
        FileHandle.standardError.write("bigtop-sound: stopped: \(error.localizedDescription)\n".data(using: .utf8)!)
        exit(1)
    }
}

let sink = Sink()
var keep: SCStream?
Task {
    do {
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: false)
        guard let display = content.displays.first else { throw NSError(domain: "bigtop-sound", code: 1, userInfo: [NSLocalizedDescriptionKey: "no display"]) }
        let filter = SCContentFilter(display: display, excludingWindows: [])
        let cfg = SCStreamConfiguration()
        cfg.capturesAudio = true
        cfg.sampleRate = rate
        cfg.channelCount = 2
        cfg.excludesCurrentProcessAudio = true
        cfg.width = 2; cfg.height = 2 // the picture isn't wanted (FFmpeg takes it)
        cfg.minimumFrameInterval = CMTime(value: 1, timescale: 1)
        let s = SCStream(filter: filter, configuration: cfg, delegate: sink)
        try s.addStreamOutput(sink, type: .audio, sampleHandlerQueue: DispatchQueue(label: "audio"))
        try await s.startCapture()
        keep = s
    } catch {
        FileHandle.standardError.write("bigtop-sound: \(error.localizedDescription)\n".data(using: .utf8)!)
        exit(1)
    }
}
RunLoop.main.run()
