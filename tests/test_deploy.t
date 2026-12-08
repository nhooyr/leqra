use strict;
use warnings;
use FindBin;
use lib $FindBin::Bin;
use LeqraTest;
use Test::More;

my $stub = <<'PERL';
#!/usr/bin/perl
use strict; use warnings; use JSON::PP; use File::Basename qw(basename); use Cwd qw(getcwd);
my $name=basename($0); my @args=@ARGV;
my %environment_file;
if ($name eq 'rsync' && $args[-1] eq 'leqra:/etc/leqra/leqra.env') {
    open my $env_file,'<',$args[-2] or die $!;
    local $/;
    $environment_file{contents} = <$env_file>;
    $environment_file{mode} = (stat $env_file)[2] & 0777;
    close $env_file;
}
open my $log,'>>',$ENV{DEPLOY_TEST_LOG} or die $!;
print {$log} encode_json({command=>$name,args=>\@args,cwd=>getcwd(),goos=>$ENV{GOOS},goarch=>$ENV{GOARCH},%environment_file}),"\n"; close $log;
if ($name eq 'go') {
    exit(($ENV{DEPLOY_TEST_ASSETS_FAIL}//'') eq '1' ? 6 : 0) if join(' ',@args) eq 'run ./src -check-assets';
    exit 7 if ($ENV{DEPLOY_TEST_GO_FAIL}//'') eq '1';
    die 'expected build' unless $args[0] eq 'build' && grep {$_ eq '-trimpath'} @args;
    for my $i (0..$#args-1) { if ($args[$i] eq '-o') { open my $f,'>',$args[$i+1] or die $!; print {$f} 'mock compiled executable'; close $f; last; } }
} elsif ($name eq 'ssh') {
    exit 8 if ($ENV{DEPLOY_TEST_SSH_FAIL}//'') eq '1';
    shift @args if $args[0] eq '-t';
    die 'unexpected host' unless shift(@args) eq 'leqra';
    $ENV{PATH}=$ENV{DEPLOY_TEST_BIN};
    system($args[0] eq 'sh' && $args[1] eq '-s' ? ('/bin/sh','-s') : @args); exit($? >> 8);
} elsif ($name eq 'rsync') {
    die 'missing source' unless -f $args[-2]; exit 9 if ($ENV{DEPLOY_TEST_RSYNC_FAIL}//'') eq '1';
} elsif ($name eq 'getent') { exit(($ENV{DEPLOY_TEST_NEW_USER}//'') eq '1' ? 1 : 0);
} elsif ($name eq 'sudo') {
    die 'unexpected sudo' unless $args[0] =~ /\A(?:useradd|mkdir|chown|systemctl|systemd-run)\z/;
    system("$ENV{DEPLOY_TEST_BIN}/$args[0]", @args[1..$#args]); exit($? >> 8);
} elsif ($name eq 'uname') {
    die 'expected uname -s' unless @args == 1 && $args[0] eq '-s';
    print(($ENV{DEPLOY_TEST_OS} // 'Linux') . "\n");
} elsif ($name eq 'systemd-run') {
    if (($ENV{DEPLOY_TEST_MAIL_FAIL}//'') eq '1') {
        print STDERR "Mock SMTP failure\n";
        exit 10;
    }
    print "Test email accepted by SMTP relay.\n";
} else { die "Unexpected mock command $name" unless $name =~ /\A(?:useradd|mkdir|chown|systemctl)\z/; }
PERL

sub deploy {
    my (%flags) = @_;
    my $args    = delete $flags{ARGS} // [];
    my $tmp     = scratch();
    my $project = "$tmp/project with spaces";
    my $dir     = "$project/deploy";
    my $script  = copy_file( root() . '/deploy/server.sh', "$dir/server.sh" );
    write_text( "$dir/leqra.service", "[Service]\n" );
    write_text( "$dir/leqra.env",     <<'ENV' );
LEQRA_ENV=production
LEQRA_SMTP_PASSWORD=${LEQRA_SMTP_PASSWORD}
ENV
    write_text( "$dir/leqra", 'preserve existing binary' );
    my $bin = "$tmp/mock bin";
    write_text( "$bin/$_", $stub, 0755 )
      for qw(go ssh rsync getent useradd mkdir chown systemctl systemd-run sudo uname);
    make_path( "$tmp/build temp", "$tmp/unrelated cwd" );
    my %env = (
        DEPLOY_TEST_UNRELATED => 'local-only-fixture',
        LEQRA_SMTP_PASSWORD   => 'fixture-password_123==',
    );
    @env{qw(PATH TMPDIR DEPLOY_TEST_LOG DEPLOY_TEST_BIN)} =
      ( "$bin:/usr/bin:/bin", "$tmp/build temp", "$tmp/commands.jsonl", $bin );
    $env{"DEPLOY_TEST_$_"} = $flags{$_} for keys %flags;
    my $result = run_cmd(
        [ '/bin/sh', $script, @$args ],
        cwd => "$tmp/unrelated cwd",
        env => \%env
    );
    my $events = -f "$tmp/commands.jsonl" ? json_lines("$tmp/commands.jsonl") : [];
    is( read_text("$dir/leqra"), 'preserve existing binary', 'existing binary is preserved' );
    opendir my $files, "$tmp/build temp" or die $!;
    is_deeply( [ grep { !/^\.\.?$/ } readdir $files ], [], 'build temporary files are removed' );
    return ( $result, $events, $project, "$tmp/build temp" );
}
for my $new ( 0, 1 ) {
    subtest(
        $new ? 'new user' : 'existing user' => sub {
            my ( $result, $events, $project, $build ) = deploy( NEW_USER => "$new" );
            is( $result->{code}, 0, $result->{err} );
            my @names = map { $_->{command} } @$events;
            is_deeply( [ @names[ 0, 1 ] ], [qw(go go)],                         'check precedes build' );
            is_deeply( $events->[0]{args}, [ 'run', './src', '-check-assets' ], 'assets checked' );
            is( scalar( grep { $_ eq 'ssh' } @names ),     2,        'two remote commands' );
            is( scalar( grep { $_ eq 'useradd' } @names ), $new,     'user creation only when needed' );
            is( $events->[0]{cwd},                         $project, 'project cwd' );
            is_deeply( [ @{ $events->[1] }{qw(goos goarch)} ], [qw(linux amd64)], 'target architecture' );
            my ($mkdir) = grep { $_->{command} eq 'mkdir' } @$events;
            ok( grep( $_ eq '/opt/leqra',     @{ $mkdir->{args} } ), 'server directory' );
            ok( grep( $_ eq '/etc/leqra',     @{ $mkdir->{args} } ), 'config directory' );
            ok( grep( $_ eq '/var/lib/leqra', @{ $mkdir->{args} } ), 'data directory' );
            my @transfers =
              map { $_->{args} } grep { $_->{command} eq 'rsync' } @$events;
            is_deeply(
                [ @{$_}[ 0 .. $#$_ - 2 ] ],
                [ '--rsync-path=sudo rsync', '-avz', '--progress' ],
                'transfer flags'
            ) for @transfers;
            is_deeply(
                [ map { $_->[-1] } @transfers ],
                [
                    'leqra:/opt/leqra/leqra-server', 'leqra:/etc/systemd/system/leqra.service',
                    'leqra:/etc/leqra/leqra.env'
                ],
                'destinations'
            );
            like( $transfers[0][-2], qr/^\Q$build\E\//, 'build under temporary directory' );
            my @controls =
              map { $_->{args} } grep { $_->{command} eq 'systemctl' } @$events;
            is_deeply(
                [
                    map {
                        ( grep { !/^-/ } @$_ )[0]
                    } @controls
                ],
                [qw(daemon-reload enable restart status)],
                'service actions'
            );
            is_deeply( [ grep { !/^-/ } @{ $controls[-1] } ], [ 'status', 'leqra' ], 'service status' );
        }
    );
}
subtest 'deployment resolves the SMTP password into a private environment file' => sub {
    my ( $r, $e, $project, $build ) = deploy();
    is( $r->{code}, 0, $r->{err} );
    my ($env_file) = grep { exists $_->{contents} } @$e;
    like(
        $env_file->{args}[-2],
        qr{^\Q$build\E/leqra-deploy\.[^/]+/leqra\.env$},
        'transfer uses the rendered file'
    );
    is_deeply(
        [ sort split /\n/,        $env_file->{contents} ],
        [ 'LEQRA_ENV=production', 'LEQRA_SMTP_PASSWORD=fixture-password_123==' ],
        'deployment file has only the expanded settings'
    );
    is( $env_file->{mode}, 0600, 'source file is private' );
    ok(
        grep( $_->{command} eq 'chown' && join( ' ', @{ $_->{args} } ) eq 'root:root /etc/leqra/leqra.env',
            @$e ),
        'root owns the installed environment file'
    );
    like(
        read_text("$project/deploy/leqra.env"),
        qr/LEQRA_SMTP_PASSWORD=\$\{LEQRA_SMTP_PASSWORD\}/,
        'template stays unexpanded'
    );
};
subtest 'asset failure stops before build and remote commands' => sub {
    my ( $r, $e ) = deploy( ASSETS_FAIL => '1' );
    is( $r->{code}, 6, 'status' );
    is_deeply( [ map { $_->{args} } @$e ], [ [ 'run', './src', '-check-assets' ] ], 'only asset check' );
};
subtest 'build failure never contacts remote' => sub {
    my ( $r, $e ) = deploy( GO_FAIL => '1' );
    isnt( $r->{code}, 0, 'failure' );
    is_deeply( [ map { $_->{command} } @$e ], [qw(go go)], 'local commands only' );
};
subtest 'ssh failure prevents transfer' => sub {
    my ( $r, $e ) = deploy( SSH_FAIL => '1' );
    isnt( $r->{code}, 0, 'failure' );
    is_deeply( [ map { $_->{command} } @$e ], [qw(go go ssh)], 'no transfers' );
};
subtest 'transfer failure prevents service changes' => sub {
    my ( $r, $e ) = deploy( RSYNC_FAIL => '1' );
    isnt( $r->{code}, 0, 'failure' );
    is( scalar( grep { $_->{command} eq 'rsync' } @$e ), 1, 'one transfer' );
    is( scalar( grep { $_->{command} eq 'ssh' } @$e ),   1, 'one remote setup' );
    ok( !grep( $_->{command} eq 'systemctl', @$e ), 'no service controls' );
};
for my $os (qw(Linux Darwin)) {
    my @commands = ( 'uname', $os eq 'Darwin' ? ('ssh') : (), qw(sudo systemd-run) );
    subtest "$os test email uses the installed service environment" => sub {
        my ( $r, $e ) = deploy( ARGS => ['--test-email'], OS => $os );
        is( $r->{code}, 0,                                      $r->{err} );
        is( $r->{out},  "Test email accepted by SMTP relay.\n", 'prints the installed command result' );
        is_deeply( [ map { $_->{command} } @$e ], \@commands, 'only the one-off service runs' );
        my @systemd_args = (
            '--wait',
            '--pipe',
            '--collect',
            '--uid=leqra',
            '--gid=leqra',
            '--working-directory=/opt/leqra',
            '--property=EnvironmentFile=-/etc/leqra/leqra.env',
            '--property=EnvironmentFile=-/etc/leqra/alerts.env',
            '/opt/leqra/leqra-server',
            '--test-email'
        );
        is_deeply( $e->[-1]{args}, \@systemd_args, 'uses the service user and environment files in order' );
        if ( $os eq 'Darwin' ) {
            is_deeply(
                $e->[1]{args},
                [ '-t', 'leqra', 'sudo', 'systemd-run', @systemd_args ],
                'runs the same command over SSH on leqra'
            );
        }
    };
    subtest "$os test email returns the installed command failure" => sub {
        my ( $r, $e ) = deploy( ARGS => ['--test-email'], MAIL_FAIL => '1', OS => $os );
        is( $r->{code}, 10,                    'propagates failure status' );
        is( $r->{err},  "Mock SMTP failure\n", 'prints the SMTP error' );
        is_deeply( [ map { $_->{command} } @$e ], \@commands, 'no deploy commands run on failure' );
    };
}
subtest 'help and invalid options skip deployment' => sub {
    for my $flag ( '-h', '--help' ) {
        my ( $r, $e ) = deploy( ARGS => [$flag] );
        is( $r->{code}, 0, "$flag succeeds" );
        like( $r->{out}, qr/--test-email/, "$flag documents the option" );
        is_deeply( $e, [], "$flag runs no external commands" );
    }
    my ( $r, $e ) = deploy( ARGS => ['--fish-completions'] );
    is( $r->{code}, 0, 'Fish completions succeed' );
    like( $r->{out}, qr/complete -c server\.sh -l test-email/, 'completes --test-email' );
    is_deeply( $e, [], 'Fish completions run no external commands' );
    for my $args ( ['--unknown'], [ '--test-email', 'extra' ] ) {
        my ( $r, $e ) = deploy( ARGS => $args );
        isnt( $r->{code}, 0, "@$args fails" );
        is_deeply( $e, [], "@$args runs no external commands" );
    }
};
done_testing;
