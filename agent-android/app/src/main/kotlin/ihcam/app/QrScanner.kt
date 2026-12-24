package ihcam.app

import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import org.webrtc.VideoFrame
import org.webrtc.VideoSink
import java.util.concurrent.ExecutorService
import java.util.concurrent.atomic.AtomicBoolean

/** Looks for QR codes in the camera picture, about three times a second. */
class QrScanner(private val worker: ExecutorService, private val onText: (String) -> Unit) : VideoSink {
    private val busy = AtomicBoolean()
    private var nextAt = 0L

    override fun onFrame(frame: VideoFrame) {
        if (frame.timestampNs < nextAt || !busy.compareAndSet(false, true)) return
        nextAt = frame.timestampNs + 300_000_000
        // The frame is only valid during this call, so its brightness is copied.
        val i420 = frame.buffer.toI420()
        if (i420 == null) {
            busy.set(false)
            return
        }
        val stride = i420.strideY
        val height = i420.height
        val width = i420.width
        val luma = ByteArray(i420.dataY.remaining()).also { i420.dataY.get(it) }
        i420.release()
        worker.execute {
            try {
                decode(luma, stride, width, height)?.let(onText)
            } finally {
                busy.set(false)
            }
        }
    }

    private fun decode(luma: ByteArray, stride: Int, width: Int, height: Int): String? {
        val source = PlanarYUVLuminanceSource(luma, stride, luma.size / stride, 0, 0, width, minOf(height, luma.size / stride), false)
        return try {
            QRCodeReader().decode(BinaryBitmap(HybridBinarizer(source)), mapOf(DecodeHintType.TRY_HARDER to true)).text
        } catch (_: ReaderException) {
            null // no code in this picture
        }
    }
}
