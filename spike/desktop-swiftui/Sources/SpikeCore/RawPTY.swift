import Darwin
import Foundation

/// A raw PTY pair and a spawned child. No `ONLCR` or any other output
/// translation: the slave is put in raw mode (`cfmakeraw`) before the child
/// starts, so bytes written by the child arrive at the master unchanged and
/// input bytes reach the child unchanged.
public struct RawPTY: Sendable {
    public let master: Int32
    public let pid: pid_t
    /// Read end of the child's status pipe (child fd 3); -1 when unused.
    public let statusFD: Int32

    public enum PTYError: Error, CustomStringConvertible {
        case call(String, Int32)
        public var description: String {
            switch self {
            case .call(let name, let err): return "\(name) failed: errno \(err) (\(String(cString: strerror(err))))"
            }
        }
    }

    public static func spawn(executable: String, arguments: [String], cols: Int, rows: Int,
                             environment: [String: String] = [:]) throws -> RawPTY {
        var master: Int32 = -1
        var slave: Int32 = -1
        var ws = winsize(ws_row: UInt16(rows), ws_col: UInt16(cols), ws_xpixel: 0, ws_ypixel: 0)
        guard openpty(&master, &slave, nil, nil, &ws) == 0 else { throw PTYError.call("openpty", errno) }

        var tio = termios()
        guard tcgetattr(slave, &tio) == 0 else { let e = errno; close(master); close(slave); throw PTYError.call("tcgetattr", e) }
        cfmakeraw(&tio)
        // Under App Sandbox, tcsetattr on the slave fd fails with EPERM (observed
        // 2026-12-11, macOS 26 / Xcode 27.2). The termios belongs to the pty pair,
        // so retry through the master fd before giving up.
        var via = "slave"
        if tcsetattr(slave, TCSANOW, &tio) != 0 {
            let slaveErr = errno
            guard slaveErr == EPERM, tcsetattr(master, TCSANOW, &tio) == 0 else {
                let e = slaveErr == EPERM ? errno : slaveErr
                close(master); close(slave)
                throw PTYError.call(slaveErr == EPERM ? "tcsetattr(slave EPERM, master)" : "tcsetattr", e)
            }
            via = "master after slave EPERM"
        }

        var check = termios()
        // cfmakeraw clears OPOST but leaves ONLCR set on Darwin; with OPOST off
        // no output translation (ONLCR included) happens, so OPOST is the check.
        guard tcgetattr(master, &check) == 0, RawPTY.isRaw(oflag: check.c_oflag, lflag: check.c_lflag) else {
            close(master); close(slave)
            throw PTYError.call("raw termios not applied (tcsetattr via \(via) returned 0)", EINVAL)
        }

        var pipeFDs: [Int32] = [-1, -1]
        guard pipe(&pipeFDs) == 0 else { let e = errno; close(master); close(slave); throw PTYError.call("pipe", e) }

        var actions: posix_spawn_file_actions_t?
        posix_spawn_file_actions_init(&actions)
        defer { posix_spawn_file_actions_destroy(&actions) }
        posix_spawn_file_actions_adddup2(&actions, slave, 0)
        posix_spawn_file_actions_adddup2(&actions, slave, 1)
        posix_spawn_file_actions_adddup2(&actions, slave, 2)
        posix_spawn_file_actions_adddup2(&actions, pipeFDs[1], 3)
        posix_spawn_file_actions_addinherit_np(&actions, 0)

        var attr: posix_spawnattr_t?
        posix_spawnattr_init(&attr)
        defer { posix_spawnattr_destroy(&attr) }
        // New session; close every fd not named in the file actions.
        posix_spawnattr_setflags(&attr, Int16(POSIX_SPAWN_SETSID | POSIX_SPAWN_CLOEXEC_DEFAULT))

        let argv = ([executable] + arguments).map { strdup($0) } + [nil]
        defer { argv.forEach { free($0) } }
        let envList = environment.map { "\($0.key)=\($0.value)" }
        let envp = envList.map { strdup($0) } + [nil]
        defer { envp.forEach { free($0) } }

        var pid: pid_t = 0
        let rc = posix_spawn(&pid, executable, &actions, &attr, argv, envp)
        close(slave)
        close(pipeFDs[1])
        guard rc == 0 else { close(master); close(pipeFDs[0]); throw PTYError.call("posix_spawn", rc) }
        _ = fcntl(master, F_SETFD, FD_CLOEXEC)
        _ = fcntl(pipeFDs[0], F_SETFD, FD_CLOEXEC)
        return RawPTY(master: master, pid: pid, statusFD: pipeFDs[0])
    }

    /// Amendment 1 item 1: true when OPOST, ICANON and ECHO are clear on the
    /// pair, read back through the master fd.
    public func rawModeVerified() -> Bool {
        var t = termios()
        guard tcgetattr(master, &t) == 0 else { return false }
        return RawPTY.isRaw(oflag: t.c_oflag, lflag: t.c_lflag)
    }

    /// OPOST off disables all output translation (ONLCR included, which
    /// `cfmakeraw` leaves set on Darwin); ICANON and ECHO off make input raw.
    public static func isRaw(oflag: tcflag_t, lflag: tcflag_t) -> Bool {
        oflag & tcflag_t(OPOST) == 0 && lflag & tcflag_t(ICANON | ECHO) == 0
    }

    public func setWindowSize(cols: Int, rows: Int) -> Int32 {
        var ws = winsize(ws_row: UInt16(rows), ws_col: UInt16(cols), ws_xpixel: 0, ws_ypixel: 0)
        return ioctl(master, TIOCSWINSZ, &ws) == 0 ? 0 : errno
    }

    public func windowSize() -> (cols: Int, rows: Int)? {
        var ws = winsize()
        guard ioctl(master, TIOCGWINSZ, &ws) == 0 else { return nil }
        return (Int(ws.ws_col), Int(ws.ws_row))
    }

    /// Writes all bytes to the master (input to the child).
    @discardableResult
    public func write(_ bytes: [UInt8]) -> Bool {
        var offset = 0
        while offset < bytes.count {
            let n = bytes[offset...].withUnsafeBytes { Darwin.write(master, $0.baseAddress, $0.count) }
            if n < 0 { if errno == EINTR || errno == EAGAIN { continue }; return false }
            offset += n
        }
        return true
    }
}
